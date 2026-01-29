package core

import (
	"context"
	"strings"

	"share-sniffer/internal/utils"
)

// Checkers 存储所有已注册的检测器
var Checkers []LinkChecker

// LinkChecker 接口定义
type LinkChecker interface {
	GetPrefix() []string
	Check(ctx context.Context, url string) utils.Result
}

// RegisterChecker 用于注册检测器
func RegisterChecker(checker LinkChecker) {
	Checkers = append(Checkers, checker)
}

// init 函数会在程序启动时【自动执行】，无需手动调用
func init() {
	// 1. 确保列表为空
	Checkers = make([]LinkChecker, 0)

	// 2. 自动注册所有网盘检测器
	RegisterChecker(&BaiduChecker{})
	RegisterChecker(&QuarkChecker{})
	RegisterChecker(&AliyunChecker{})
}

// Adapter 核心适配器：根据 URL 自动匹配检测器
func Adapter(ctx context.Context, urlStr string) utils.Result {
	for _, checker := range Checkers {
		for _, prefix := range checker.GetPrefix() {
			if strings.HasPrefix(urlStr, prefix) {
				return checker.Check(ctx, urlStr)
			}
		}
	}
	// 如果没有匹配的检测器
	return utils.Result{Error: utils.Invalid, Msg: "不支持的链接"}
}