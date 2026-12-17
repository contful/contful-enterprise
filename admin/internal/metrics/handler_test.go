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
)

// 本文件的职责（v1.9.4）：
//   1. /metrics 端点在 **admin 主路由**上的行为回归 —— 200 + Prometheus 文本 +
//      正确的 Content-Type + 指标族齐全；db == nil 时不输出 DB 池指标；非 GET 404。
//   2. HTTP 指标中间件 Middleware() 真的在记数（否则 /metrics 里的 HTTP 计数永远 0）。
//   3. 源码守卫：admin/main.go **必须**注册 r.GET("/metrics", metricsHandler.Metrics)
//      并挂 metrics.Middleware()，且不得再出现「独立指标端口」方案（v1.9.4 已回退）。
//      与 openapi 的 TestOpenAPIMainHasNoMetricsRoute 对称：那边守「没有」，
//      这边守「有」—— 企业版指标只在 Admin API(:9080) 提供。

// newMetricsEngine 构造最小 gin 引擎：Middleware() + GET /metrics → Handler.Metrics。
// 与 main.go 的挂法保持一致（中间件在路由前 Use，handler 为 NewHandler(db).Metrics）。
func newMetricsEngine() *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(Middleware())
	r.GET("/metrics", NewHandler(nil).Metrics)
	return r
}

// doMetricsRequest 发一个请求并返回响应记录。
func doMetricsRequest(r *gin.Engine, method, target, accept string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, nil)
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

// metricsFamilies 是 admin /metrics 必须输出的指标族（v1.9.3 起的稳定契约）。
var metricsFamilies = []string{
	"contful_uptime_seconds",
	"contful_http_requests_total",
	"contful_http_requests_2xx",
	"contful_http_requests_4xx",
	"contful_http_requests_5xx",
	"contful_schedule_runs_total",
	"contful_schedule_published_total",
	"contful_schedule_unpublished_total",
	"contful_schedule_skipped_total",
	"contful_schedule_errors_total",
	"contful_content_published_total",
	"contful_api_token_calls_total",
}

// TestMetricsEndpointServesPrometheusText 主路由 GET /metrics 的输出契约。
func TestMetricsEndpointServesPrometheusText(t *testing.T) {
	w := doMetricsRequest(newMetricsEngine(), http.MethodGet, "/metrics", "")

	if w.Code != http.StatusOK {
		t.Fatalf("GET /metrics 状态码 = %d, want %d（body=%q）", w.Code, http.StatusOK, w.Body.String())
	}

	const wantContentType = "text/plain; version=0.0.4"
	if ct := w.Header().Get("Content-Type"); ct != wantContentType {
		t.Errorf("Content-Type = %q, want %q", ct, wantContentType)
	}

	body := w.Body.String()
	for _, name := range metricsFamilies {
		// 每个族都要有 TYPE 行（Prometheus 解析器认它）与一条样本行（值随之输出）
		if !strings.Contains(body, "# TYPE "+name+" ") {
			t.Errorf("指标 %s 缺少 # TYPE 行", name)
		}
		if !hasSampleLine(body, name) {
			t.Errorf("指标 %s 缺少样本行（形如 `%s 123`）", name, name)
		}
	}

	// db == nil（NewHandler(nil)）→ 不应输出 DB 连接池指标，也不该 panic。
	if strings.Contains(body, "contful_db_pool_") {
		t.Error("db 为 nil 时不应输出 contful_db_pool_* 指标")
	}
}

// TestMetricsEndpointAcceptVariants Accept 头只影响 Content-Type，不影响响应内容。
func TestMetricsEndpointAcceptVariants(t *testing.T) {
	r := newMetricsEngine()

	cases := []struct {
		name        string
		accept      string
		wantPrefix  string
		wantExactCT string
	}{
		{name: "空 Accept", accept: "", wantExactCT: "text/plain; version=0.0.4"},
		{name: "text/plain", accept: "text/plain", wantExactCT: "text/plain; version=0.0.4"},
		{name: "其它 Accept", accept: "application/json", wantPrefix: "text/plain"},
	}
	for _, tc := range cases {
		w := doMetricsRequest(r, http.MethodGet, "/metrics", tc.accept)
		if w.Code != http.StatusOK {
			t.Fatalf("[%s] 状态码 = %d, want 200", tc.name, w.Code)
		}
		ct := w.Header().Get("Content-Type")
		switch {
		case tc.wantExactCT != "" && ct != tc.wantExactCT:
			t.Errorf("[%s] Content-Type = %q, want %q", tc.name, ct, tc.wantExactCT)
		case tc.wantPrefix != "" && !strings.HasPrefix(ct, tc.wantPrefix):
			t.Errorf("[%s] Content-Type = %q, want 前缀 %q", tc.name, ct, tc.wantPrefix)
		}
		// 内容与 Accept 无关：始终是指标文本
		if !strings.Contains(w.Body.String(), "contful_uptime_seconds") {
			t.Errorf("[%s] 响应体缺少 contful_uptime_seconds", tc.name)
		}
	}
}

// TestMetricsEndpointRejectsNonGET 只有 GET 注册在 /metrics 上，其它方法 404。
func TestMetricsEndpointRejectsNonGET(t *testing.T) {
	r := newMetricsEngine()

	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodPatch} {
		w := doMetricsRequest(r, method, "/metrics", "")
		if w.Code != http.StatusNotFound {
			t.Errorf("%s /metrics 状态码 = %d, want %d（只注册了 GET）", method, w.Code, http.StatusNotFound)
		}
		if strings.Contains(w.Body.String(), "contful_uptime_seconds") {
			t.Errorf("%s /metrics 不应返回指标文本", method)
		}
	}
}

// TestMiddlewareRecordsHTTPMetrics 中间件必须真的在记数。
//
// 用「请求前后差值」断言，避免受同包其它测试累积值影响。
func TestMiddlewareRecordsHTTPMetrics(t *testing.T) {
	r := newMetricsEngine()

	beforeTotal := G().httpTotal.Load()
	before2xx := G().http2xx.Load()

	if w := doMetricsRequest(r, http.MethodGet, "/metrics", ""); w.Code != http.StatusOK {
		t.Fatalf("GET /metrics 状态码 = %d, want 200", w.Code)
	}

	if got, want := G().httpTotal.Load(), beforeTotal+1; got != want {
		t.Errorf("http_requests_total 增量后 = %d, want %d", got, want)
	}
	if got, want := G().http2xx.Load(), before2xx+1; got != want {
		t.Errorf("http_requests_2xx 增量后 = %d, want %d", got, want)
	}
}

// TestAdminMainRegistersMetricsRoute 源码守卫（与 openapi 的
// TestOpenAPIMainHasNoMetricsRoute 对称）：
// admin/main.go 必须保留主路由上的 /metrics 注册与 HTTP 指标中间件，
// 且不得再出现已回退的「独立指标端口」方案残留。
func TestAdminMainRegistersMetricsRoute(t *testing.T) {
	src := readAdminMain(t)

	// 主路由注册：允许 r.GET( "/metrics", metricsHandler.Metrics ) 这类空白差异
	routeRe := regexp.MustCompile(`\.(?:GET|Any)\(\s*"/metrics"\s*,\s*metricsHandler\.Metrics\s*,?\s*\)`)
	hits := routeRe.FindAllString(src, -1)
	switch {
	case len(hits) == 0:
		t.Error(`admin/main.go 里找不到 /metrics 主路由注册（期望 r.GET("/metrics", metricsHandler.Metrics)）` +
			" —— 企业版指标只在 Admin API(:9080) 提供，不能丢")
	case len(hits) > 1:
		t.Errorf("admin/main.go 里 /metrics 注册了 %d 次，期望恰好 1 次（重复注册）", len(hits))
	}

	if !strings.Contains(src, "metrics.Middleware()") {
		t.Error("admin/main.go 未挂 metrics.Middleware() —— HTTP 指标计数会永远是 0")
	}
	if !strings.Contains(src, "metrics.NewHandler(") {
		t.Error("admin/main.go 未构造 metrics.NewHandler(db) —— /metrics 的 DB 池指标会缺失")
	}

	// 已回退的「独立指标端口」方案不得复活（v1.9.4 定稿：无独立端口 / 无配置项）
	for _, banned := range []string{
		"metrics.NewServer", // 独立 http.Server 构造
		"metrics.NewMux",    // 独立 ServeMux
		"metricsSrv",        // 独立 server 生命周期管理
		"metrics_host",      // 配置项（yaml / mapstructure）
		"metrics_port",      // 配置项（yaml / mapstructure）
		"MetricsHost",       // ServerConfig 字段
		"MetricsPort",       // ServerConfig 字段
	} {
		if strings.Contains(src, banned) {
			t.Errorf("admin/main.go 出现已回退的独立指标端口方案残留：%q", banned)
		}
	}
}

// hasSampleLine 判断文本里是否存在 `<name> <value>` 形式的样本行。
func hasSampleLine(body, name string) bool {
	for _, line := range strings.Split(body, "\n") {
		if strings.HasPrefix(line, name+" ") {
			return true
		}
	}
	return false
}

// readAdminMain 读取 admin/main.go（本包位于 admin/internal/metrics）。
func readAdminMain(t *testing.T) string {
	t.Helper()
	path := filepath.Join("..", "..", "main.go")
	data, err := os.ReadFile(path)
	if err != nil {
		abs, _ := filepath.Abs(path)
		t.Fatalf("读取 admin/main.go 失败（%s）: %v", abs, err)
	}
	return string(data)
}
