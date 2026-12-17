// Copyright © 2026-present reepu.com
// SPDX-License-Identifier: Apache-2.0
package metrics

import (
	"net"
	"net/http"
	"strings"
	"time"
)

// 独立指标端口的默认绑定。
//
// 默认只监听回环地址（127.0.0.1）：v1.9.4 把 /metrics 从主路由搬到独立端口，
// 目的就是「不要让指标端点跟着主端口一起对外暴露」。绑 127.0.0.1 时，只有同机
// （同 Pod / 同主机）的 Prometheus 能抓到 —— 这是最安全的默认。
//
// 代价：跨主机 / 跨 Pod 抓取（Prometheus 在别的机器上）必须显式放开：
//
//	server:
//	  metrics_host: "0.0.0.0"   # 监听所有网卡
//	  metrics_port: "9090"
//
// 放开后请用 K8s NetworkPolicy / 安全组把 9090 的访问来源限制到抓取方，
// 因为 /metrics **没有鉴权**（它是纯指标文本，不要挂业务中间件）。
const (
	// DefaultHost 独立指标端口的默认监听地址（仅本机可访问）。
	DefaultHost = "127.0.0.1"
	// DefaultPort 独立指标端口的默认端口。
	DefaultPort = "9090"
)

// Disabled 报告 metrics_port 是否表示「关闭独立指标端口」。
//
// 语义（与 config 的注释一一对应）：
//   - ""   → 关闭
//   - "0"  → 关闭
//   - 其它 → 视为端口号
//
// 关闭后 /metrics 在任何端口都不可用（主端口也已在 v1.9.4 移除该路由）。
func Disabled(port string) bool {
	p := strings.TrimSpace(port)
	return p == "" || p == "0"
}

// Addr 组装独立指标端口的监听地址。
//
// 端口关闭（见 Disabled）时返回空串，调用方据此跳过 metrics server 的启动。
// host 为空时回退 DefaultHost（127.0.0.1），保证「不给 host 就不会对外暴露」。
func Addr(host, port string) string {
	if Disabled(port) {
		return ""
	}
	h := strings.TrimSpace(host)
	if h == "" {
		h = DefaultHost
	}
	return net.JoinHostPort(h, strings.TrimSpace(port))
}

// PortOf 从 "host:port" 或 ":port" 中取出端口部分，解析失败返回空串。
func PortOf(addr string) string {
	_, port, err := net.SplitHostPort(strings.TrimSpace(addr))
	if err != nil {
		return ""
	}
	return port
}

// Conflicts 判断独立指标地址与主服务地址是否抢同一个端口。
//
// 只比端口不比 host：同机监听同一端口必然 bind 失败（无论 host 是否相同），
// 而两者的 host 语义本来就不同（主服务写 ":9080"。）。
// 命中时由调用方打 warning 日志（不 fatal —— 主服务不应该因为指标端口挂掉）。
func Conflicts(metricsAddr, mainAddr string) bool {
	p1, p2 := PortOf(metricsAddr), PortOf(mainAddr)
	return p1 != "" && p1 == p2
}

// NewMux 构造独立指标端口的 http.Handler。
//
// 只注册 GET /metrics，不挂任何业务中间件（无鉴权 / 无安全头 / 无审计 / 无限流）——
// 这就是个纯指标文本端点，跑在独立端口和独立 http.Server 上。
func NewMux(h *Handler) *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("/metrics", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if h == nil {
			http.Error(w, "metrics handler not configured", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		if r.Method == http.MethodHead {
			return
		}
		_, _ = w.Write([]byte(h.Render()))
	})
	return mux
}

// NewServer 构造只提供 /metrics 的独立 http.Server。
//
// 返回值 enabled 为 false 表示 metrics_port 被配置为关闭（"" 或 "0"），此时
// server 为 nil，调用方不应启动它。
func NewServer(host, port string, h *Handler) (srv *http.Server, enabled bool) {
	addr := Addr(host, port)
	if addr == "" {
		return nil, false
	}
	return &http.Server{
		Addr:              addr,
		Handler:           NewMux(h),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}, true
}
