package core

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	ihttp "share-sniffer/internal/http"
	"share-sniffer/internal/utils"
)

type QuarkChecker struct{}

// GetPrefix 实现接口：定义支持的链接前缀
func (c *QuarkChecker) GetPrefix() []string {
	return []string{"https://pan.quark.cn/s/"}
}

func (c *QuarkChecker) Check(ctx context.Context, urlStr string) utils.Result {
	// 1. 提取参数
	pwdId, passcode, err := c.extractParamsQuark(urlStr)
	if err != nil {
		return utils.Result{Error: utils.Malformed, Msg: "无效的URL格式"}
	}

	// 2. 构造请求
	// 恢复使用 POST 请求
	apiURL := "https://drive-h.quark.cn/1/clouddrive/share/sharepage/token"

	// 构造 JSON Body
	payload := map[string]string{
		"pwd_id":   pwdId,
		"passcode": passcode,
	}
	jsonBody, _ := json.Marshal(payload)
	
	start := time.Now()
	
	// 创建 POST 请求
	req, err := ihttp.NewRequestWithContext(ctx, http.MethodPost, apiURL, bytes.NewBuffer(jsonBody))
	if err != nil {
		return utils.Result{Error: utils.Unknown, Msg: "创建请求失败", Data: utils.ResultData{Elapsed: 0}}
	}

	// 设置必要的 Header
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36")
	req.Header.Set("Referer", urlStr)

	// 发送请求 (带重试)
	resp, err := ihttp.DoWithRetry(ctx, req, 3)
	elapsed := time.Since(start).Milliseconds()

	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || strings.Contains(err.Error(), "timeout") {
			return utils.Result{Error: utils.Timeout, Msg: "请求超时", Data: utils.ResultData{Elapsed: elapsed}}
		}
		return utils.Result{Error: utils.Unknown, Msg: "网络错误", Data: utils.ResultData{Elapsed: elapsed}}
	}
	defer ihttp.CloseResponse(resp)

	// 读取响应
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return utils.Result{Error: utils.Unknown, Msg: "读取响应失败", Data: utils.ResultData{Elapsed: elapsed}}
	}

	// 3. 解析结果
	var quarkResp struct {
		Status int    `json:"status"`
		Code   int    `json:"code"`
		Message string `json:"message"`
		Data   struct {
			Title string `json:"title"`
		} `json:"data"`
	}

	if err := json.Unmarshal(body, &quarkResp); err != nil {
		return utils.Result{Error: utils.Unknown, Msg: "解析响应失败", Data: utils.ResultData{Elapsed: elapsed}}
	}

	// 4. 判定状态
	// Status=200 且 Code=0 代表链接有效
	if quarkResp.Status == 200 && quarkResp.Code == 0 {
		name := quarkResp.Data.Title
		if name == "" {
			name = "夸克分享文件"
		}
		return utils.Result{
			Error: utils.Valid,
			Msg:   "有效",
			Data:  utils.ResultData{Name: name, Elapsed: elapsed},
		}
	}

	// 其他情况视为失效
	msg := quarkResp.Message
	if msg == "" {
		msg = "链接失效"
	}
	return utils.Result{
		Error: utils.Invalid,
		Msg:   msg,
		Data:  utils.ResultData{Elapsed: elapsed},
	}
}

func (c *QuarkChecker) extractParamsQuark(urlStr string) (string, string, error) {
	// 兼容性处理：自动去掉链接中的 # 及其后缀
	if idx := strings.Index(urlStr, "#"); idx != -1 {
		urlStr = urlStr[:idx]
	}

	// 正则匹配 pwd_id
	re := regexp.MustCompile(`pan\.quark\.cn/s/([a-zA-Z0-9]+)`)
	matches := re.FindStringSubmatch(urlStr)

	if len(matches) < 2 {
		return "", "", errors.New("invalid url")
	}

	return matches[1], "", nil
}