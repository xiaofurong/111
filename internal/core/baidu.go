package core

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"

	myhttp "share-sniffer/internal/http" // 引入全局 HTTP 客户端包
	"share-sniffer/internal/utils"
)

type BaiduChecker struct{}

// GetPrefix 定义百度网盘的前缀
func (c *BaiduChecker) GetPrefix() []string {
	return []string{"https://pan.baidu.com/s/"}
}

func (c *BaiduChecker) Check(ctx context.Context, urlStr string) utils.Result {
	// 1. 设置超时
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	start := time.Now()

	// 2. 构造请求
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, urlStr, nil)
	if err != nil {
		return utils.Result{Error: utils.Unknown, Msg: "请求创建失败", Data: utils.ResultData{Elapsed: 0}}
	}

	// 3. 伪装 Header (关键)
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36")
	req.Header.Set("Referer", "https://pan.baidu.com/")
	req.Header.Set("Connection", "keep-alive") // 显式声明保持连接

	// 4. 【核心修复】使用全局单例客户端！
	// 不再每次 `&http.Client{}`，而是复用 TCP 连接池
	// GetNoRedirectClient() 返回的是一个禁止自动跳转的全局 Client
	client := myhttp.GetNoRedirectClient()

	resp, err := client.Do(req)
	elapsed := time.Since(start).Milliseconds()

	// 5. 错误处理
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || strings.Contains(err.Error(), "timeout") {
			return utils.Result{Error: utils.Timeout, Msg: "超时", Data: utils.ResultData{Elapsed: elapsed}}
		}
		return utils.Result{Error: utils.Unknown, Msg: "连接中断", Data: utils.ResultData{Elapsed: elapsed}}
	}
	defer resp.Body.Close()

	// 6. 【新增】检测是否被封 IP (403 Forbidden)
	if resp.StatusCode == 403 {
		return utils.Result{Error: utils.Unknown, Msg: "IP被百度暂时屏蔽", Data: utils.ResultData{Elapsed: elapsed}}
	}

	// 读取内容
	buffer := make([]byte, 4096)
	n, _ := resp.Body.Read(buffer)
	html := string(buffer[:n])

	// 7. 判定逻辑
	if resp.StatusCode == 404 || 
	   strings.Contains(html, "百度网盘-链接不存在") || 
	   strings.Contains(html, "啊哦，你来晚了") || 
	   strings.Contains(html, "分享的文件已经被取消") {
		return utils.Result{Error: utils.Invalid, Msg: "失效", Data: utils.ResultData{Elapsed: elapsed}}
	}

	// 提取标题
	title := "百度网盘文件"
	re := regexp.MustCompile(`<title>(.*?)</title>`)
	matches := re.FindStringSubmatch(html)
	if len(matches) > 1 {
		rawTitle := matches[1]
		if parts := strings.Split(rawTitle, " 提取码"); len(parts) > 0 {
			title = strings.TrimSpace(parts[0])
		} else if parts := strings.Split(rawTitle, " - 百度网盘"); len(parts) > 0 {
			title = strings.TrimSpace(parts[0])
		}
	}
	
	if strings.Contains(title, "链接不存在") {
		return utils.Result{Error: utils.Invalid, Msg: "失效", Data: utils.ResultData{Elapsed: elapsed}}
	}

	return utils.Result{
		Error: utils.Valid, 
		Msg:   "有效", 
		Data:  utils.ResultData{Name: title, Elapsed: elapsed},
	}
}