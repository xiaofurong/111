package check

import (
	"bufio"
	"context"
	"fmt"
	"log"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	fyneDialog "fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/storage"
	"fyne.io/fyne/v2/widget"
	"github.com/samber/lo"
	sqweekDialog "github.com/sqweek/dialog"
	"share-sniffer/internal/config"
	"share-sniffer/internal/core"
	"share-sniffer/internal/database"
	"share-sniffer/internal/utils"
	"share-sniffer/internal/workerpool"
)

type taskResult struct {
	index  int
	result utils.Result
}

type headerLayout struct { widths []float32 }
func (l *headerLayout) Layout(o []fyne.CanvasObject, s fyne.Size) {
	x := float32(0)
	for i, obj := range o {
		if i < len(l.widths) {
			obj.Move(fyne.NewPos(x, 0))
			obj.Resize(fyne.NewSize(l.widths[i], s.Height))
			x += l.widths[i]
		}
	}
}
func (l *headerLayout) MinSize(o []fyne.CanvasObject) fyne.Size {
	w := float32(0)
	for _, width := range l.widths { w += width }
	return fyne.NewSize(w, 30)
}

// loadToTable 加载资源
func (q *CheckUI) loadToTable() {
	q.isFiltered = false
	q.filterButton.SetText("只看死链")
	q.filterButton.Disable()
	q.deleteButton.Disable()
	q.importButton.Disable()

	isDB := strings.HasSuffix(strings.ToLower(q.state.FilePath), ".db")
	q.isDBMode = isDB

	var tableData [][]string

	if isDB {
		var err error
		q.dbManager, err = database.NewManager(q.state.FilePath)
		if err != nil {
			q.dialogProvider.ShowError("数据库打开失败: " + err.Error())
			return
		}
		
		q.importButton.Enable()
		
		resList, err := q.dbManager.GetAllResources()
		if err != nil {
			q.dialogProvider.ShowError("读取数据失败: " + err.Error())
			return
		}

		if len(resList) == 0 {
			q.dialogProvider.ShowInfo("数据库连接成功，但未找到有效数据。", "提示")
		} else {
			fyne.Do(func() {
				q.dialogProvider.ShowInfo(fmt.Sprintf("成功读取 %d 条资源！\n渲染表格可能需要几秒钟，请稍候...", len(resList)), "加载成功")
			})
		}

		tableData = make([][]string, len(resList))
		for i, item := range resList {
			status := item.CheckStatus
			if status == "" { 
				// 初始状态根据 is_valid 判断
				if item.IsValid {
					status = "待检测"
				} else {
					status = "失效(历史)"
				}
			}
			elapsed := ""
			if item.CheckElapsed > 0 { elapsed = fmt.Sprintf("%d", item.CheckElapsed) }
			info := item.CheckInfo
			if info == "" {
				runes := []rune(item.Content)
				if len(runes) > 20 { info = string(runes[:20]) + "..." } else { info = item.Content }
			}
			tableData[i] = []string{fmt.Sprintf("%d", i+1), item.Link, status, elapsed, info}
		}
		
		if len(resList) > 0 {
			q.filterButton.Enable()
			q.deleteButton.Enable()
		}

	} else {
		// 文本模式 (略)
		var links []string
		var scanner *bufio.Scanner
		if q.state.FileURI != nil {
			r, _ := storage.Reader(q.state.FileURI)
			scanner = bufio.NewScanner(r)
		} else {
			f, _ := os.Open(q.state.FilePath)
			scanner = bufio.NewScanner(f)
		}
		if scanner != nil {
			for scanner.Scan() {
				line := strings.TrimSpace(scanner.Text())
				if line != "" && supportedLinks(line) {
					links = append(links, line)
				}
			}
		}
		tableData = make([][]string, len(links))
		for i, link := range links {
			tableData[i] = []string{fmt.Sprintf("%d", i+1), link, "待检测", "", ""}
		}
	}

	q.tableDataWrapper.Mutex.Lock()
	q.tableDataWrapper.Data = tableData
	q.tableDataWrapper.Mutex.Unlock()
	q.fullTableData = tableData

	fyne.Do(func() {
		h := q.createHeaderContainer()
		t := q.createDataTable(q.tableDataWrapper.Data, &q.tableDataWrapper.Mutex)
		q.updateTableDisplay(h, t)
	})
}

func (q *CheckUI) ImportTxtData() {
	if !q.isDBMode || q.dbManager == nil { return }
	filename, err := sqweekDialog.File().Filter("文本文件", "txt").Title("选择要导入的链接文件").Load()
	if err != nil || filename == "" { return }

	f, err := os.Open(filename)
	if err != nil {
		q.dialogProvider.ShowError(err.Error())
		return
	}
	defer f.Close()

	var newLinks []string
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line != "" && supportedLinks(line) {
			newLinks = append(newLinks, line)
		}
	}

	if len(newLinks) == 0 {
		q.dialogProvider.ShowInfo("未发现有效链接", "提示")
		return
	}

	count, err := q.dbManager.BatchInsert(newLinks)
	if err != nil {
		q.dialogProvider.ShowError("导入失败: " + err.Error())
		return
	}
	q.dialogProvider.ShowInfo(fmt.Sprintf("导入 %d 条", count), "成功")
	q.loadToTable()
}

// CheckFile 开始检测
func (q *CheckUI) CheckFile() {
	if q.isChecking {
		if q.stopChan != nil { close(q.stopChan) }
		q.isChecking = false
		q.fileCheckButton.SetText("开始检测")
		q.fileEntry.Enable()
		q.fileOpenButton.Enable()
		q.importButton.Enable()
		return
	}

	q.stopChan = make(chan struct{})
	q.isChecking = true
	q.fileEntry.Disable()
	q.fileOpenButton.Disable()
	q.importButton.Disable()
	q.fileCheckButton.SetText("停止检测")

	concurrency := int(q.concurrencySlider.Value)
	pool := workerpool.NewWorkerPool(concurrency)
	pool.Start()

	q.tableDataWrapper.Mutex.RLock()
	dataLen := len(q.tableDataWrapper.Data)
	q.tableDataWrapper.Mutex.RUnlock()

	var validCount, invalidCount int32
	var totalProcessed int32

	dbWriteChan := make(chan database.Resource, 2000) 
	// 信号量控制：最多 1000 个在跑
	trafficLight := make(chan struct{}, 1000)

	// 1. 心跳
	go func() {
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-q.stopChan: return
			case <-ticker.C:
				v := atomic.LoadInt32(&validCount)
				i := atomic.LoadInt32(&invalidCount)
				t := atomic.LoadInt32(&totalProcessed)
				log.Printf(">>> [心跳] 进度: %d/%d (有效: %d, 死链: %d)", t, dataLen, v, i)
			}
		}
	}()

	// 2. DB 写入
	go func() {
		defer func() { if r := recover(); r != nil { log.Printf("DB Panic: %v", r) } }()
		var buffer []database.Resource
		ticker := time.NewTicker(1 * time.Second)
		defer ticker.Stop()

		flushDB := func() {
			if len(buffer) > 0 && q.isDBMode && q.dbManager != nil {
				err := q.dbManager.BatchUpdateStatus(buffer)
				if err != nil { log.Printf("DB Error: %v", err) }
				buffer = nil
			}
		}

		for {
			select {
			case item, ok := <-dbWriteChan:
				if !ok { flushDB(); return }
				buffer = append(buffer, item)
				if len(buffer) >= 200 { flushDB() }
			case <-ticker.C:
				flushDB()
			}
		}
	}()

	// 3. 任务分发
	go func() {
		defer func() { if r := recover(); r != nil { log.Printf("Dispatcher Panic: %v", r) } }()

		for i := 0; i < dataLen; i++ {
			select {
			case <-q.stopChan: return
			default:
			}

			index := i
			q.tableDataWrapper.Mutex.RLock()
			// status := q.tableDataWrapper.Data[index][2] // 不再读取状态来判断是否跳过
			urlStr := q.tableDataWrapper.Data[index][1]
			q.tableDataWrapper.Mutex.RUnlock()

			// === 修改点：删除了跳过逻辑 ===
			// 原来的代码：if status == utils.ValidTxt || status == utils.InvalidTxt { continue }
			// 现在：强制重新检测所有链接，这样才能把错误的 "1" 修正为 "0"

			trafficLight <- struct{}{}

			pool.Submit(workerpool.Task{
				URL: urlStr,
				Func: func(ctx context.Context) interface{} {
					defer func() { if r := recover(); r != nil {} }()
					
					var res utils.Result
					maxRetries := 2
					for attempt := 1; attempt <= maxRetries; attempt++ {
						res = core.Adapter(ctx, urlStr)
						if res.Error == utils.Valid || res.Error == utils.Invalid { break }
						errMsg := strings.ToLower(res.Msg)
						if strings.Contains(errMsg, "network_changed") || strings.Contains(errMsg, "timeout") {
							if attempt < maxRetries {
								time.Sleep(time.Duration(attempt) * time.Second)
								continue
							}
						} else { break }
					}

					// 数据库写入逻辑 (死链=0, 有效=1)
					if q.isDBMode {
						statusText := "未知"
						isValid := false // 默认 0 (IsValie=0)

						if res.Error == utils.Valid { 
							statusText = utils.ValidTxt
							isValid = true // 如果检测成功，标记为 1 (IsValid=1)
						}
						// 如果 res.Error == utils.Invalid, isValid 保持 false (即 0)
						if res.Error == utils.Invalid { statusText = utils.InvalidTxt }
						if res.Error == utils.Malformed { statusText = utils.MalformedTxt }
						if res.Error == utils.Timeout { statusText = utils.TimeoutTxt }
						
						info := res.Msg
						if res.Error == utils.Valid { info = res.Data.Name }

						select {
						case dbWriteChan <- database.Resource{
							Link:         urlStr,
							CheckStatus:  statusText,
							CheckElapsed: res.Data.Elapsed,
							CheckInfo:    info,
							IsValid:      isValid, // 【核心】：死链会写入 0 (false)，有效会写入 1 (true)
						}:
						case <-time.After(5 * time.Second):
						}
					}

					return taskResult{index: index, result: res}
				},
			})
		}
	}()

	// 4. UI 刷新
	go func() {
		defer func() { if r := recover(); r != nil { log.Printf("UI Panic: %v", r) } }()

		results := pool.Results()
		var uiBuffer []taskResult
		ticker := time.NewTicker(1 * time.Second)
		defer ticker.Stop()

		flushUI := func() {
			count := len(uiBuffer)
			if count == 0 { return }

			q.tableDataWrapper.Mutex.Lock()
			for _, item := range uiBuffer {
				idx := item.index
				checkRes := item.result
				txt := "其他"
				if checkRes.Error == utils.Valid {
					txt = utils.ValidTxt
					atomic.AddInt32(&validCount, 1)
				} else if checkRes.Error == utils.Invalid {
					txt = utils.InvalidTxt
					atomic.AddInt32(&invalidCount, 1)
				} else if checkRes.Error == utils.Timeout {
					txt = utils.TimeoutTxt
				}

				q.tableDataWrapper.Data[idx][2] = txt
				q.tableDataWrapper.Data[idx][3] = fmt.Sprintf("%d", checkRes.Data.Elapsed)
				if checkRes.Error == utils.Valid {
					q.tableDataWrapper.Data[idx][4] = checkRes.Data.Name
				} else {
					q.tableDataWrapper.Data[idx][4] = checkRes.Msg
				}
				atomic.AddInt32(&totalProcessed, 1)
			}
			q.tableDataWrapper.Mutex.Unlock()

			for i := 0; i < count; i++ {
				<-trafficLight
			}

			uiBuffer = nil
			fyne.Do(func() { q.resultTable.Refresh() })
		}

		for {
			select {
			case <-q.stopChan:
				pool.Stop()
				goto DONE
			
			case res, ok := <-results:
				if !ok { goto DONE }
				uiBuffer = append(uiBuffer, res.Value.(taskResult))
				if len(uiBuffer) >= 500 { flushUI() }

			case <-ticker.C:
				flushUI()
			}
		}
	DONE:
		close(dbWriteChan)
		q.isChecking = false
		fyne.Do(func() {
			q.fileCheckButton.SetText("开始检测")
			q.fileEntry.Enable()
			q.fileOpenButton.Enable()
			q.importButton.Enable()
			q.resultTable.Refresh()
			if q.isDBMode {
				q.filterButton.Enable()
				q.deleteButton.Enable()
			}
			q.dialogProvider.ShowInfo(fmt.Sprintf("检测结束\n有效: %d\n死链: %d", validCount, invalidCount), "完成")
		})
	}()
}

func (q *CheckUI) ToggleFilter() {
	q.tableDataWrapper.Mutex.Lock()
	defer q.tableDataWrapper.Mutex.Unlock()

	if q.isFiltered {
		q.tableDataWrapper.Data = q.fullTableData
		q.filterButton.SetText("只看死链")
		q.isFiltered = false
	} else {
		var filtered [][]string
		for _, row := range q.fullTableData {
			if strings.Contains(row[2], "失效") || strings.Contains(row[2], "无效") || strings.Contains(row[2], "过期") {
				filtered = append(filtered, row)
			}
		}
		q.tableDataWrapper.Data = filtered
		q.filterButton.SetText("显示全部")
		q.isFiltered = true
	}
	fyne.Do(func() {
		h := q.createHeaderContainer()
		t := q.createDataTable(q.tableDataWrapper.Data, &q.tableDataWrapper.Mutex)
		q.updateTableDisplay(h, t)
	})
}

func (q *CheckUI) DeleteInvalid() {
	if !q.isDBMode || q.dbManager == nil { return }
	
	fyneDialog.NewConfirm("高能预警", "确定要从数据库【resources表】中永久删除所有检测为【死链】的记录吗？\n此操作不可恢复！", func(ok bool) {
		if ok {
			count, err := q.dbManager.DeleteInvalid()
			if err != nil {
				q.dialogProvider.ShowError("删除失败: " + err.Error())
				return
			}
			
			var newData [][]string
			for _, row := range q.fullTableData {
				// is_valid 为 0 的会被删除
				if !strings.Contains(row[2], "失效") && !strings.Contains(row[2], "无效") && !strings.Contains(row[2], "过期") {
					row[0] = fmt.Sprintf("%d", len(newData)+1)
					newData = append(newData, row)
				}
			}
			
			q.tableDataWrapper.Mutex.Lock()
			q.fullTableData = newData
			q.tableDataWrapper.Data = newData
			q.isFiltered = false
			q.tableDataWrapper.Mutex.Unlock()
			
			fyne.Do(func() {
				q.filterButton.SetText("只看死链")
				h := q.createHeaderContainer()
				t := q.createDataTable(q.tableDataWrapper.Data, &q.tableDataWrapper.Mutex)
				q.updateTableDisplay(h, t)
				q.dialogProvider.ShowInfo(fmt.Sprintf("成功删除了 %d 条死链记录", count), "清理完成")
			})
		}
	}, q.window).Show()
}

func (q *CheckUI) createHeaderContainer() *fyne.Container {
	widths := []float32{50, 350, 80, 70, 150}
	layout := &headerLayout{widths: widths}
	c := container.New(layout)
	labels := []string{"序号", "资源链接", "状态", "耗时", "信息"}
	for _, l := range labels {
		lbl := widget.NewLabel(l)
		lbl.TextStyle = fyne.TextStyle{Bold: true}
		c.Add(container.NewPadded(lbl))
	}
	return c
}

func (q *CheckUI) createDataTable(data [][]string, mu *sync.RWMutex) *container.Scroll {
	table := widget.NewTable(
		func() (int, int) {
			if mu != nil { mu.RLock(); defer mu.RUnlock() }
			return len(data), 5
		},
		func() fyne.CanvasObject { return container.NewPadded(widget.NewLabel("")) },
		func(id widget.TableCellID, obj fyne.CanvasObject) {
			c := obj.(*fyne.Container)
			c.Objects = nil
			if mu != nil { mu.RLock(); defer mu.RUnlock() }
			if id.Row < len(data) && id.Col < len(data[id.Row]) {
				txt := data[id.Row][id.Col]
				lbl := widget.NewLabel(txt)
				if id.Col == 2 {
					if txt == utils.ValidTxt { lbl.Importance = widget.SuccessImportance }
					if strings.Contains(txt, "失效") || strings.Contains(txt, "无效") { lbl.Importance = widget.DangerImportance }
					if txt == "检测中..." { lbl.Importance = widget.WarningImportance }
				}
				c.Objects = []fyne.CanvasObject{lbl}
			}
		},
	)
	widths := []float32{50, 350, 80, 70, 150}
	for i, w := range widths { table.SetColumnWidth(i, w) }
	return container.NewScroll(table)
}

func (q *CheckUI) updateTableDisplay(h *fyne.Container, t *container.Scroll) {
	c := container.NewBorder(h, nil, nil, nil, t)
	q.resultTable.Objects = []fyne.CanvasObject{c}
	q.resultTable.Refresh()
}

func supportedLinks(u string) bool {
	return lo.ContainsBy(config.GetSupportedLinks(), func(p string) bool { return strings.HasPrefix(u, p) })
}