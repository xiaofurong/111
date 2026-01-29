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

type AliyunChecker struct{}

func (c *AliyunChecker) GetPrefix() []string {
	return []string{
		"https://www.alipan.com/s/",
		"https://www.aliyundrive.com/s/",
	}
}

func (c *AliyunChecker) Check(ctx context.Context, urlStr string) utils.Result {
	// 1. 提取 share_id
	shareID, err := c.extractShareID(urlStr)
	if err != nil {
		return utils.Result{Error: utils.Malformed, Msg: "链接格式错误"}
	}

	// 2. 使用官方 API (POST)
	apiURL := "https://api.aliyundrive.com/adrive/v3/share_link/get_share_by_anonymous"
	payload := map[string]string{"share_id": shareID}
	jsonBody, _ := json.Marshal(payload)

	start := time.Now()
	
	req, err := ihttp.NewRequestWithContext(ctx, http.MethodPost, apiURL, bytes.NewBuffer(jsonBody))
	if err != nil {
		return utils.Result{Error: utils.Unknown, Msg: "创建请求失败", Data: utils.ResultData{Elapsed: 0}}
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Referer", "https://www.aliyundrive.com/")
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36")

	// 发送请求
	resp, err := ihttp.DoWithRetry(ctx, req, 2)
	elapsed := time.Since(start).Milliseconds()

	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || strings.Contains(err.Error(), "timeout") {
			return utils.Result{Error: utils.Timeout, Msg: "超时", Data: utils.ResultData{Elapsed: elapsed}}
		}
		return utils.Result{Error: utils.Unknown, Msg: "网络错误", Data: utils.ResultData{Elapsed: elapsed}}
	}
	defer ihttp.CloseResponse(resp)

	body, _ := io.ReadAll(resp.Body)
	
	// 3. 解析
	var aliResp struct {
		Code string `json:"code"`
		Message string `json:"message"`
		ShareName string `json:"share_name"`
	}
	json.Unmarshal(body, &aliResp)

	// 4. 判定
	// 有文件名 = 1 (有效)
	if aliResp.ShareName != "" {
		return utils.Result{
			Error: utils.Valid,
			Msg:   "有效",
			Data:  utils.ResultData{Name: aliResp.ShareName, Elapsed: elapsed},
		}
	}

	// 明确错误码 = 0 (失效)
	if aliResp.Code == "ShareLink.Cancelled" || aliResp.Code == "ShareLink.NotFound" || aliResp.Code == "ShareLink.Forbidden" {
		return utils.Result{Error: utils.Invalid, Msg: "失效", Data: utils.ResultData{Elapsed: elapsed}}
	}

	return utils.Result{Error: utils.Invalid, Msg: "失效或未知", Data: utils.ResultData{Elapsed: elapsed}}
}

func (c *AliyunChecker) extractShareID(urlStr string) (string, error) {
	re := regexp.MustCompile(`/s/([a-zA-Z0-9]+)`)
	matches := re.FindStringSubmatch(urlStr)
	if len(matches) < 2 {
		return "", errors.New("invalid url")
	}
	return matches[1], nil
}