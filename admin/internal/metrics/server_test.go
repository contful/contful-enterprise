// Copyright © 2026-present reepu.com
// SPDX-License-Identifier: Apache-2.0
package metrics

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/contful/contful/admin/internal/config"
)

// 本文件守 v1.9.4 的「/metrics 独立端口」契约：
//   1. 独立端口只提供 GET /metrics（不挂业务中间件）；
//   2. metrics_port 为空/0 时关闭（返回 nil）；
//   3. 主路由不得再注册 /metrics（源码断言，main.go 依赖 DB 无法在单测里跑）；
//   4. metrics 包的默认绑定与 config 包的默认值必须一致。

func TestDisabled(t *testing.T) {
	cases := []struct {
		name string
		port string
		want bool
	}{
		{name: "空串 = 关闭", port: "", want: true},
		{name: "0 = 关闭", port: "0", want: true},
		{name: "带空格的 0 = 关闭", port: " 0 ", want: true},
		{name: "默认端口 = 开启", port: DefaultPort, want: false},
		{name: "自定义端口 = 开启", port: "9100", want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := Disabled(tc.port); got != tc.want {
				t.Fatalf("Disabled(%q) = %v, want %v", tc.port, got, tc.want)
			}
		})
	}
}

func TestAddr(t *testing.T) {
	cases := []struct {
		name string
		host string
		port string
		want string
	}{
		{name: "默认绑定", host: DefaultHost, port: DefaultPort, want: "127.0.0.1:9090"},
		{name: "host 为空回退 127.0.0.1", host: "", port: "9090", want: "127.0.0.1:9090"},
		{name: "显式放开所有网卡", host: "0.0.0.0", port: "9090", want: "0.0.0.0:9090"},
		{name: "端口关闭 → 空地址", host: DefaultHost, port: "", want: ""},
		{name: "端口为 0 → 空地址", host: DefaultHost, port: "0", want: ""},
		{name: "端口两侧空格被裁剪", host: "127.0.0.1", port: " 9100 ", want: "127.0.0.1:9100"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := Addr(tc.host, tc.port); got != tc.want {
				t.Fatalf("Addr(%q, %q) = %q, want %q", tc.host, tc.port, got, tc.want)
			}
		})
	}
}

func TestNewServerDisabled(t *testing.T) {
	for _, port := range []string{"", "0"} {
		srv, enabled := NewServer(DefaultHost, port, nil)
		if enabled || srv != nil {
			t.Fatalf("metrics_port=%q 应关闭独立指标端口，实际 enabled=%v srv=%v", port, enabled, srv)
		}
	}
}

func TestNewServerEnabled(t *testing.T) {
	srv, enabled := NewServer(DefaultHost, DefaultPort, NewHandler(nil))
	if !enabled || srv == nil {
		t.Fatal("默认配置应启用独立指标端口")
	}
	if srv.Addr != "127.0.0.1:9090" {
		t.Fatalf("srv.Addr = %q, want 127.0.0.1:9090", srv.Addr)
	}
	if srv.Handler == nil {
		t.Fatal("srv.Handler 不能为 nil")
	}
	if srv.ReadHeaderTimeout == 0 {
		t.Fatal("srv.ReadHeaderTimeout 应有默认值（避免慢连接攻击）")
	}
}

func TestNewMuxOnlyServesMetrics(t *testing.T) {
	mux := NewMux(NewHandler(nil))

	t.Run("GET /metrics 返回 Prometheus 文本", func(t *testing.T) {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/metrics", nil))

		if w.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", w.Code)
		}
		if ct := w.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/plain") {
			t.Fatalf("Content-Type = %q, want text/plain 前缀", ct)
		}
		body := w.Body.String()
		if !strings.Contains(body, "contful_uptime_seconds") {
			t.Fatalf("响应缺少 contful_uptime_seconds，body=%q", body)
		}
	})

	t.Run("HEAD /metrics 无 body", func(t *testing.T) {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(http.MethodHead, "/metrics", nil))

		if w.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", w.Code)
		}
		if w.Body.Len() != 0 {
			t.Fatalf("HEAD 不应返回 body，实际 %q", w.Body.String())
		}
	})

	t.Run("POST /metrics 405", func(t *testing.T) {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/metrics", nil))

		if w.Code != http.StatusMethodNotAllowed {
			t.Fatalf("status = %d, want 405", w.Code)
		}
	})

	t.Run("其它路径 404（独立端口只暴露 /metrics）", func(t *testing.T) {
		for _, p := range []string{"/", "/health", "/metrics/extra"} {
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, p, nil))
			if w.Code != http.StatusNotFound {
				t.Fatalf("GET %s = %d, want 404", p, w.Code)
			}
		}
	})

	t.Run("handler 为 nil 时 503（不 panic）", func(t *testing.T) {
		w := httptest.NewRecorder()
		NewMux(nil).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/metrics", nil))

		if w.Code != http.StatusServiceUnavailable {
			t.Fatalf("status = %d, want 503", w.Code)
		}
	})
}

func TestPortOf(t *testing.T) {
	cases := map[string]string{
		"127.0.0.1:9090": "9090",
		":9080":          "9080",
		"0.0.0.0:9090":   "9090",
		"not-an-addr":    "",
		"":               "",
	}
	for addr, want := range cases {
		if got := PortOf(addr); got != want {
			t.Fatalf("PortOf(%q) = %q, want %q", addr, got, want)
		}
	}
}

func TestConflicts(t *testing.T) {
	cases := []struct {
		name      string
		metrics   string
		main      string
		conflicts bool
	}{
		{name: "同端口冲突", metrics: "127.0.0.1:9080", main: ":9080", conflicts: true},
		{name: "不同端口不冲突", metrics: "127.0.0.1:9090", main: ":9080", conflicts: false},
		{name: "空地址不算冲突", metrics: "", main: ":9080", conflicts: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := Conflicts(tc.metrics, tc.main); got != tc.conflicts {
				t.Fatalf("Conflicts(%q, %q) = %v, want %v", tc.metrics, tc.main, got, tc.conflicts)
			}
		})
	}
}

// TestDefaultsMatchConfig 交叉断言 metrics 包与 config 包的默认绑定一致。
//
// 两处常量是「同一份约定的两个落点」（config 不能反向依赖 metrics —— 那会把
// gin/gorm 拖进配置包），任何一侧改动都会让本用例失败。
func TestDefaultsMatchConfig(t *testing.T) {
	if DefaultHost != config.DefaultMetricsHost {
		t.Fatalf("metrics.DefaultHost=%q != config.DefaultMetricsHost=%q", DefaultHost, config.DefaultMetricsHost)
	}
	if DefaultPort != config.DefaultMetricsPort {
		t.Fatalf("metrics.DefaultPort=%q != config.DefaultMetricsPort=%q", DefaultPort, config.DefaultMetricsPort)
	}
}

// metricsRouteRegisterRe 匹配「在任何 gin 路由组上注册 /metrics」的写法。
//
// 不能只查 `r.GET("/metrics"` —— 换个接收者（`api.GET`）、换个方法（`r.Any` /
// `r.Handle`）、多打一个空格（`r.GET( "/metrics"`）都能绕过字面量匹配。
// 因此按「`.方法( 可选空白 "/metrics"`」扫，并额外覆盖 gin 的
// `Handle(httpMethod, relativePath, handlers)` 写法（方法名在前、路径在后）；
// 注意 `HandleFunc` 是 net/http 的 ServeMux（独立端口用的就是它，不该误报）。
var metricsRouteRegisterRe = regexp.MustCompile(
	`\.(GET|POST|PUT|DELETE|PATCH|Any)\(\s*"/metrics"|\.Handle\(\s*"\w+"\s*,\s*"/metrics"`)

// TestMainRouterHasNoMetricsRoute 源码断言：admin/main.go 不得在主路由注册 /metrics。
//
// runServer() 依赖数据库，无法在单测里构造整个路由，因此退一步守「注册动作」
// 本身：只要主路由上不再出现任何形式的 /metrics 注册，且独立端口已接线
// （metrics.NewServer），这条契约就成立。
func TestMainRouterHasNoMetricsRoute(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("..", "..", "main.go"))
	if err != nil {
		t.Fatalf("读取 admin/main.go 失败: %v", err)
	}
	code := string(src)

	if m := metricsRouteRegisterRe.FindString(code); m != "" {
		t.Fatalf("admin/main.go 仍在主路由注册了 /metrics（命中 %q）：v1.9.4 起必须由独立端口提供（主端口对外且该端点无鉴权）", m)
	}
	if !strings.Contains(code, "metrics.NewServer(") {
		t.Fatal("admin/main.go 未调用 metrics.NewServer(...)：独立指标端口没有接线")
	}
	if !strings.Contains(code, "metricsSrv.Shutdown(") {
		t.Fatal("admin/main.go 未在优雅关闭里 Shutdown 独立指标服务")
	}
}

// TestMetricsRouteRegisterReCatchesVariants 守上面那条正则本身：常见绕过写法
// 必须都被它抓到，否则断言就是假绿。
func TestMetricsRouteRegisterReCatchesVariants(t *testing.T) {
	bad := []string{
		`r.GET("/metrics", metricsHandler.Metrics)`,
		`api.GET("/metrics", metricsHandler.Metrics)`,
		`protected.Any("/metrics", metricsHandler.Metrics)`,
		`r.Handle("GET", "/metrics", metricsHandler.Metrics)`,
		`r.GET( "/metrics", metricsHandler.Metrics)`,
		`g.POST("/metrics", metricsHandler.Metrics)`,
	}
	for _, line := range bad {
		if !metricsRouteRegisterRe.MatchString(line) {
			t.Fatalf("正则漏掉了这种注册写法: %s", line)
		}
	}

	// 反例：不该误报的（独立端口的 ServeMux 注册、普通业务路由、以及只提名字的注释）
	good := []string{
		`mux.HandleFunc("/metrics", func(w http.ResponseWriter, r *http.Request) {`,
		`r.GET("/health", func(c *gin.Context) {`,
		`// 详见 metrics.NewServer(...)`,
	}
	for _, line := range good {
		if metricsRouteRegisterRe.MatchString(line) {
			t.Fatalf("正则误报了不该命中的写法: %s", line)
		}
	}
}

// TestGinHandlerStillRenders 守护 gin 版处理器（保留给直连/调试场景）不回归。
func TestGinHandlerStillRenders(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/metrics", NewHandler(nil).Metrics)

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/metrics", nil))

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	if !strings.Contains(w.Body.String(), "contful_uptime_seconds") {
		t.Fatalf("响应缺少 contful_uptime_seconds: %q", w.Body.String())
	}
}
