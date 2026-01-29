package check

import (
	"fmt"
	"image/color"
	"runtime"
	"strings"
	"sync"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/data/binding"
	fyneDialog "fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/storage"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
	"share-sniffer/internal/database"
	"share-sniffer/internal/ui/icons"
	"share-sniffer/internal/ui/state"
	"share-sniffer/internal/utils"
)

type DialogProvider interface {
	ShowError(message string)
	ShowInfo(message string, title string)
	ShowTxt(message string, title string)
}

type CheckUI struct {
	window         fyne.Window
	state          *state.AppState
	resultTable    *fyne.Container
	isChecking     bool
	stopChan       chan struct{}
	dialogProvider DialogProvider
	
	dbManager      *database.Manager
	isDBMode       bool 

	tableDataWrapper struct {
		Data  [][]string
		Mutex sync.RWMutex
	}
	fullTableData [][]string

	// UI组件
	fileEntry         *EntryWithEnterKeyEvent
	fileOpenButton    *widget.Button
	fileCheckButton   *widget.Button
	concurrencySlider *widget.Slider
	concurrencyLabel  *widget.Label
	
	// 数据库操作按钮
	importButton      *widget.Button // 新增：导入按钮
	filterButton      *widget.Button
	deleteButton      *widget.Button
	isFiltered        bool
}

type EntryWithEnterKeyEvent struct {
	widget.Entry
	OnEnterKey func()
}

func (q *EntryWithEnterKeyEvent) KeyDown(key *fyne.KeyEvent) {
	q.Entry.KeyDown(key)
	if key.Name == fyne.KeyReturn || key.Name == fyne.KeyEnter {
		if q.OnEnterKey != nil { q.OnEnterKey() }
	}
}

func NewCheckTab(window fyne.Window, state *state.AppState) *container.TabItem {
	ui := &CheckUI{
		window:         window,
		state:          state,
		isChecking:     false,
		stopChan:       make(chan struct{}),
		dialogProvider: getDialogProvider(window),
	}
	return ui.createTab()
}

func (q *CheckUI) createTab() *container.TabItem {
	spacer := canvas.NewRectangle(color.Transparent)
	spacer.SetMinSize(fyne.NewSize(1, 1))

	q.fileEntry = &EntryWithEnterKeyEvent{}
	q.fileEntry.ExtendBaseWidget(q.fileEntry)
	q.fileEntry.SetPlaceHolder("请打开 .db 数据库文件，或导入 .txt")

	q.fileOpenButton = &widget.Button{Text: "打开资源", OnTapped: q.OpenFile, Icon: theme.FileIcon()}
	q.fileCheckButton = &widget.Button{Text: "开始检测", OnTapped: q.CheckFile, Icon: theme.SearchIcon()}

	// 并发控制
	cpuCores := runtime.NumCPU()
	recommendMax := cpuCores * 2
	if recommendMax > 32 { recommendMax = 32 }
	recommendStr := fmt.Sprintf("(推荐: %d-%d)", cpuCores, recommendMax)
	
	concurrencyData := binding.NewFloat()
	concurrencyData.Set(float64(cpuCores))

	q.concurrencyLabel = widget.NewLabel(fmt.Sprintf("并行数: %d %s", cpuCores, recommendStr))
	q.concurrencySlider = widget.NewSliderWithData(1, 64, concurrencyData)
	q.concurrencySlider.Step = 1
	q.concurrencySlider.OnChanged = func(f float64) {
		val := int(f)
		riskMsg := ""
		if val > 16 { riskMsg = " [易触发风控]" }
		if val > 4 { riskMsg = " [含迅雷请调低]" }
		q.concurrencyLabel.SetText(fmt.Sprintf("并行数: %d%s", val, riskMsg))
	}

	// === 数据库管理按钮组 ===
	// 新增：导入文本按钮
	q.importButton = widget.NewButton("导入文本", q.ImportTxtData)
	q.importButton.Icon = theme.ContentAddIcon()
	q.importButton.Disable() // 默认禁用，打开DB后启用

	q.filterButton = widget.NewButton("只看死链", q.ToggleFilter)
	q.filterButton.Icon = theme.ContentRemoveIcon()
	q.filterButton.Disable()

	q.deleteButton = widget.NewButton("清理死链", q.DeleteInvalid)
	q.deleteButton.Icon = theme.DeleteIcon()
	q.deleteButton.Importance = widget.DangerImportance
	q.deleteButton.Disable()

	// 布局：第一行
	topRow1 := container.NewBorder(nil, nil,
		container.NewHBox(widget.NewLabel("资源:"), q.fileOpenButton),
		nil,
		q.fileEntry,
	)
	
	// 布局：第二行 (并行设置 + 操作按钮)
	topRow2 := container.NewBorder(nil, nil,
		container.NewHBox(q.fileCheckButton, widget.NewLabel("|"), q.importButton, q.filterButton, q.deleteButton),
		container.NewHBox(q.concurrencyLabel),
		q.concurrencySlider,
	)

	fileVbox := container.NewVBox(topRow1, topRow2)

	tableContainer := container.NewScroll(createEmptyTable())
	
	bg := loadBg()
	if bg != nil {
		q.resultTable = container.NewPadded(container.NewStack(bg, tableContainer))
	} else {
		q.resultTable = container.NewPadded(tableContainer)
	}

	content := container.NewBorder(
		fileVbox, nil, nil, nil,
		q.resultTable,
	)

	return container.NewTabItemWithIcon("资源管理", theme.SearchIcon(), container.NewPadded(content))
}

func createEmptyTable() *widget.Table {
	return widget.NewTable(
		func() (int, int) { return 0, 0 },
		func() fyne.CanvasObject { return widget.NewLabel("") },
		func(id widget.TableCellID, obj fyne.CanvasObject) {},
	)
}

func loadBg() *canvas.Image {
	bg := canvas.NewImageFromResource(icons.LogoBg)
	if bg == nil { return nil }
	bg.FillMode = canvas.ImageFillContain
	return bg
}

type FyneDialogProvider struct { window fyne.Window }
func (d *FyneDialogProvider) ShowError(msg string) { fyneDialog.ShowError(fmt.Errorf("%s", msg), d.window) }
func (d *FyneDialogProvider) ShowInfo(msg, title string) { fyneDialog.ShowInformation(title, msg, d.window) }
func (d *FyneDialogProvider) ShowTxt(msg, title string) {
	dialog := fyneDialog.NewCustom(title, "确定", container.NewVBox(widget.NewLabel(msg)), d.window)
	dialog.Resize(fyne.NewSize(200, 100))
	dialog.Show()
}
func getDialogProvider(w fyne.Window) DialogProvider {
	if !utils.IsDesktop() { return &FyneDialogProvider{window: w} }
	return getDesktopDialogProvider(w)
}

func (q *CheckUI) OpenFile() {
	if !utils.IsDesktop() { q.openFileWithFyneDialog() } else { q.openFileWithSqweekDialog() }
}

func (q *CheckUI) openFileWithFyneDialog() {
	fileDialog := fyneDialog.NewFileOpen(func(uri fyne.URIReadCloser, err error) {
		if err != nil || uri == nil { return }
		defer uri.Close()
		filename := uri.URI().String()
		if strings.HasPrefix(filename, "file://") { filename = filename[7:] }
		q.fileEntry.SetText(filename)
		q.state.FilePath = filename
		q.state.FileURI = uri.URI()
		q.loadToTable()
	}, q.window)
	fileDialog.SetFilter(storage.NewExtensionFileFilter([]string{".txt", ".db"}))
	fileDialog.Show()
}