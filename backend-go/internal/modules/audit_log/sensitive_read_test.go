package audit_log

import (
	"testing"
)

// TestSensitiveReadCoversProxyLogs 代理日志的查看/下载必须被审计。
//
// 背景：日志里可能有客户端 IP、URI、上游地址；
// 下载动作等于把一份流量样本带走，属于敏感读取。
// 这里锁定路径后缀，防止有人把 /download 改成 /file 之后审计静默失效。
func TestSensitiveReadCoversProxyLogs(t *testing.T) {
	sensitive := []string{
		"/api/v1/ssl-proxies/svc-1/logs",
		"/api/v1/ssl-proxies/svc-1/logs/download",
		"/api/v1/tcps-proxies/svc-1/logs",
		"/api/v1/tcps-proxies/svc-1/logs/download",
	}

	// 列表类接口不该被当成敏感读取，否则审计表会被常规浏览刷满。
	notSensitive := []string{
		"/api/v1/ssl-proxies",
		"/api/v1/tcps-proxies",
		"/api/v1/ssl-proxies/logs/sources",
	}

	for _, p := range sensitive {
		if !isSensitiveRead(p) {
			t.Errorf("%s 应被判定为敏感读取", p)
		}
	}
	for _, p := range notSensitive {
		if isSensitiveRead(p) {
			t.Errorf("%s 不应被判定为敏感读取", p)
		}
	}
}
