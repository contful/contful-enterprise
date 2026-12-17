// Copyright © 2026-present reepu.com
// SPDX-License-Identifier: Apache-2.0
package metrics

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// Handler renders /metrics in Prometheus format.
type Handler struct {
	db *gorm.DB
}

// NewHandler creates a metrics handler with optional DB for pool stats.
func NewHandler(db *gorm.DB) *Handler {
	return &Handler{db: db}
}

// Render 生成 Prometheus 暴露格式的指标文本。
//
// 纯函数（只读 Registry 与 DB 池快照），不依赖 gin —— 这样独立指标端口
// （见 server.go 的 NewMux）与 gin 处理器可以共用同一份渲染逻辑。
func (h *Handler) Render() string {
	var b strings.Builder
	b.WriteString(global.PrometheusText())

	// DB pool stats (if available)
	if h != nil && h.db != nil {
		if sqlDB, err := h.db.DB(); err == nil {
			stats := sqlDB.Stats()
			b.WriteString("# HELP contful_db_pool_open_connections Open database connections.\n")
			b.WriteString("# TYPE contful_db_pool_open_connections gauge\n")
			b.WriteString(fmt.Sprintf("contful_db_pool_open_connections %d\n", stats.OpenConnections))
			b.WriteString("# HELP contful_db_pool_in_use In-use database connections.\n")
			b.WriteString("# TYPE contful_db_pool_in_use gauge\n")
			b.WriteString(fmt.Sprintf("contful_db_pool_in_use %d\n", stats.InUse))
			b.WriteString("# HELP contful_db_pool_idle Idle database connections.\n")
			b.WriteString("# TYPE contful_db_pool_idle gauge\n")
			b.WriteString(fmt.Sprintf("contful_db_pool_idle %d\n", stats.Idle))
			b.WriteString("# HELP contful_db_pool_wait_count Connections waiting for pool.\n")
			b.WriteString("# TYPE contful_db_pool_wait_count counter\n")
			b.WriteString(fmt.Sprintf("contful_db_pool_wait_count %d\n", stats.WaitCount))
			b.WriteString("# HELP contful_db_pool_max_idle_closed Closed idle connections.\n")
			b.WriteString("# TYPE contful_db_pool_max_idle_closed counter\n")
			b.WriteString(fmt.Sprintf("contful_db_pool_max_idle_closed %d\n", stats.MaxIdleClosed))
		}
	}

	return b.String()
}

// Metrics 是 gin 处理器形式（保留给单元测试 / 反向代理直连场景）。
//
// 注意：v1.9.4 起主路由**不再注册** `/metrics`（主端口对外，指标端点无鉴权）；
// 生产流量的 /metrics 由独立端口上的 NewMux 提供（见 server.go）。
func (h *Handler) Metrics(c *gin.Context) {
	contentType := c.GetHeader("Accept")
	if strings.Contains(contentType, "text/plain") || contentType == "" {
		c.Header("Content-Type", "text/plain; version=0.0.4")
	}

	c.String(http.StatusOK, h.Render())
}
