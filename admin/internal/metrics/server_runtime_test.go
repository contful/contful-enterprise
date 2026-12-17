// Copyright © 2026-present reepu.com
// SPDX-License-Identifier: Apache-2.0
package metrics

import (
	"context"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"
)

// 本文件是「独立指标端口」的运行时验收（QA）：
// server_test.go 用 httptest.ResponseRecorder 验 mux 语义，这里补两件 recorder
// 验不到的事：
//   1. 真的起一个监听 + 真的走一遍 TCP/HTTP 请求 + 真的能优雅关闭；
//   2. metrics 端口 bind 失败时只返回 error（调用方记 error 日志继续跑主服务），
//      不会 panic、不会退出进程。
//
// 注意：测试自身只绑 127.0.0.1:0（临时端口），不占 9090，可与本机其它服务共存。

// freePort 申请一个临时端口后立刻释放，返回该端口号。
func freePort(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("申请临时端口失败: %v", err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	return PortOf(addr)
}

// TestNewServerServesRealSocketAndShutsDownGracefully 验收：
// 独立指标 server 真的能提供 GET /metrics，且 Shutdown 能在超时内干净退出。
func TestNewServerServesRealSocketAndShutsDownGracefully(t *testing.T) {
	srv, enabled := NewServer(DefaultHost, DefaultPort, NewHandler(nil))
	if !enabled || srv == nil {
		t.Fatal("默认配置应启用独立指标端口")
	}

	// Serve(ln) 不看 srv.Addr，因此可以绑临时端口来避免占 9090
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("监听临时端口失败: %v", err)
	}
	served := make(chan error, 1)
	go func() { served <- srv.Serve(ln) }()

	url := "http://" + ln.Addr().String() + "/metrics"
	resp, err := (&http.Client{Timeout: 5 * time.Second}).Get(url)
	if err != nil {
		t.Fatalf("GET %s 失败: %v", url, err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/plain") {
		t.Fatalf("Content-Type = %q, want text/plain 前缀", ct)
	}
	if !strings.Contains(string(body), "contful_uptime_seconds") {
		t.Fatalf("响应缺少 contful_uptime_seconds，body=%q", body)
	}

	// 优雅关闭：Shutdown 必须在超时内返回 nil，且 Serve 返回 ErrServerClosed
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		t.Fatalf("Shutdown 失败: %v", err)
	}
	select {
	case err := <-served:
		if err != http.ErrServerClosed {
			t.Fatalf("Serve 返回 %v，期望 http.ErrServerClosed", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Serve 在 Shutdown 后没有退出（主服务的 shutdownCtx 会被它拖住）")
	}
}

// TestNewServerBindFailureReturnsError 验收「指标端口启动失败不影响主服务」的前提：
// 端口被占用时 ListenAndServe 只返回 error，不 panic、不阻塞调用方。
func TestNewServerBindFailureReturnsError(t *testing.T) {
	// 先占住一个端口，再让指标 server 去绑同一个端口
	occupied, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("占用端口失败: %v", err)
	}
	defer func() { _ = occupied.Close() }()

	port := PortOf(occupied.Addr().String())
	srv, enabled := NewServer(DefaultHost, port, NewHandler(nil))
	if !enabled || srv == nil {
		t.Fatalf("metrics_port=%q 应被视为开启", port)
	}

	// 必须在超时内返回 error（否则 main.go 里那个 goroutine 会永久不返回）
	done := make(chan error, 1)
	go func() { done <- srv.ListenAndServe() }()

	select {
	case err := <-done:
		if err == nil {
			t.Fatal("端口被占用时 ListenAndServe 不应返回 nil")
		}
		if err == http.ErrServerClosed {
			t.Fatalf("端口被占用时应返回 bind 错误，实际 %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("端口被占用时 ListenAndServe 没有返回（会拖住指标服务 goroutine）")
	}
}

// TestNewServerBindsEphemeralPort 验收 NewServer 真的按 host:port 监听（而非写死 9090）。
func TestNewServerBindsEphemeralPort(t *testing.T) {
	port := freePort(t)
	srv, enabled := NewServer(DefaultHost, port, NewHandler(nil))
	if !enabled || srv == nil {
		t.Fatalf("metrics_port=%q 应被视为开启", port)
	}
	if want := "127.0.0.1:" + port; srv.Addr != want {
		t.Fatalf("srv.Addr = %q, want %q", srv.Addr, want)
	}

	ln, err := net.Listen("tcp", srv.Addr)
	if err != nil {
		t.Fatalf("按 srv.Addr=%q 无法监听: %v", srv.Addr, err)
	}
	_ = ln.Close()
}
