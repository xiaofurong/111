package core

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"

	"share-sniffer/internal/utils"
)

type BaiduChecker struct{}

// GetPrefix 定义百度网盘的前缀
func (c *BaiduChecker) GetPrefix() []string {
	return []string{"https://pan.baidu.com/s/"}
}

func (c *BaiduChecker) Check(ctx context.Context, urlStr string) utils.Result {
	// 【关键修改1】设置硬超时：5秒内没结果直接掐断，不磨叽
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	start := time.Now()

	// 构造请求
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, urlStr, nil)
	if err != nil {
		return utils.Result{Error: utils.Unknown, Msg: "请求创建失败", Data: utils.ResultData{Elapsed: 0}}
	}

	// 伪装浏览器
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36")
	req.Header.Set("Referer", "https://pan.baidu.com/")
	// Cookie 可选，有时能减少验证码干扰
	req.Header.Set("Cookie", "PANWEB=1")

	// 【关键修改2】创建一个不重试、禁止自动跳转的 Client
	client := &http.Client{
		// 这里虽然有 Context 控制超时，但 Client 设置 Timeout 是双重保险
		Timeout: 5 * time.Second, 
		// 禁止自动跳转：因为百度失效链接有时会重定向到 error.html，我们需要拦截 302 状态
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse 
		},
	}

	// 发送请求 (只发一次，失败绝不重试)
	resp, err := client.Do(req)
	elapsed := time.Since(start).Milliseconds()

	// 错误处理
	if err != nil {
		// 如果是超时，返回 Timeout 状态，UI 会显示黄色但不会卡住
		if errors.Is(err, context.DeadlineExceeded) || strings.Contains(err.Error(), "timeout") {
			return utils.Result{Error: utils.Timeout, Msg: "超时(已跳过)", Data: utils.ResultData{Elapsed: elapsed}}
		}
		return utils.Result{Error: utils.Unknown, Msg: "网络错误", Data: utils.ResultData{Elapsed: elapsed}}
	}
	defer resp.Body.Close()

	// 读取响应头和部分 Body（为了性能只读前 4KB，足够判断了）
	buffer := make([]byte, 4096)
	n, _ := resp.Body.Read(buffer)
	html := string(buffer[:n])

	// === 判定逻辑 ===

	// 1. 明确的失效标识
	if resp.StatusCode == 404 || 
	   strings.Contains(html, "百度网盘-链接不存在") || 
	   strings.Contains(html, "啊哦，你来晚了") || 
	   strings.Contains(html, "分享的文件已经被取消") {
		return utils.Result{Error: utils.Invalid, Msg: "失效", Data: utils.ResultData{Elapsed: elapsed}}
	}

	// 2. 提取标题 (如果有效)
	title := "百度网盘文件"
	re := regexp.MustCompile(`<title>(.*?)</title>`)
	matches := re.FindStringSubmatch(html)
	if len(matches) > 1 {
		rawTitle := matches[1]
		// 标题通常格式："文件名 提取码:xxxx - 百度网盘"
		if parts := strings.Split(rawTitle, " 提取码"); len(parts) > 0 {
			title = strings.TrimSpace(parts[0])
		} else if parts := strings.Split(rawTitle, " - 百度网盘"); len(parts) > 0 {
			title = strings.TrimSpace(parts[0])
		}
	}
	
	// 如果标题是“百度网盘-链接不存在”，再次确认失效
	if strings.Contains(title, "链接不存在") {
		return utils.Result{Error: utils.Invalid, Msg: "失效", Data: utils.ResultData{Elapsed: elapsed}}
	}

	// 3. 默认视为有效（只要没报错、没404、没包含失效文字）
	return utils.Result{
		Error: utils.Valid, 
		Msg:   "有效", 
		Data:  utils.ResultData{Name: title, Elapsed: elapsed},
	}
}