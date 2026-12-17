// Copyright © 2026-present reepu.com
// SPDX-License-Identifier: Apache-2.0
package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/spf13/viper"
)

// 本文件守 v1.9.4 的独立指标端口配置契约：
//   - 默认 127.0.0.1:9090（不对外暴露）
//   - 配置文件里显式写 "" / "0" 表示「关闭独立指标端口」，不能被默认值兜底成 9090
//   - METRICS_PORT / METRICS_HOST 环境变量可覆盖

func TestMetricsDefaults(t *testing.T) {
	v := viper.New()
	setDefaults(v)

	if got := v.GetString("server.metrics_port"); got != DefaultMetricsPort {
		t.Fatalf("server.metrics_port 默认值 = %q, want %q", got, DefaultMetricsPort)
	}
	if got := v.GetString("server.metrics_host"); got != DefaultMetricsHost {
		t.Fatalf("server.metrics_host 默认值 = %q, want %q", got, DefaultMetricsHost)
	}
	if DefaultMetricsPort != "9090" || DefaultMetricsHost != "127.0.0.1" {
		t.Fatalf("默认绑定被改成 %s:%s（原意：默认只监听回环地址，不对外暴露）",
			DefaultMetricsHost, DefaultMetricsPort)
	}
}

func TestPostLoadMetricsHostFallback(t *testing.T) {
	c := &Config{}
	c.PostLoad()

	if c.Server.MetricsHost != DefaultMetricsHost {
		t.Fatalf("PostLoad 后 metrics_host = %q, want %q", c.Server.MetricsHost, DefaultMetricsHost)
	}
	// metrics_port 不做兜底："" 是「刻意关闭」，兜底会把关闭变成开启
	if c.Server.MetricsPort != "" {
		t.Fatalf("PostLoad 不应给 metrics_port 兜底，实际 %q", c.Server.MetricsPort)
	}
}

func TestMetricsEnvOverride(t *testing.T) {
	t.Setenv("METRICS_PORT", "9100")
	t.Setenv("METRICS_HOST", "0.0.0.0")

	v := viper.New()
	readEnvOverrides(v)

	if got := v.GetString("server.metrics_port"); got != "9100" {
		t.Fatalf("METRICS_PORT 未映射到 server.metrics_port，实际 %q", got)
	}
	if got := v.GetString("server.metrics_host"); got != "0.0.0.0" {
		t.Fatalf("METRICS_HOST 未映射到 server.metrics_host，实际 %q", got)
	}
}

// writeTempConfig 在临时目录写一份 console.yaml 并返回其所在目录。
func writeTempConfig(t *testing.T, body string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "console.yaml"), []byte(body), 0o600); err != nil {
		t.Fatalf("写入临时配置失败: %v", err)
	}
	return dir
}

const baseConsoleConfig = `
security:
  secret: "0123456789abcdef0123456789abcdef"
database:
  host: "localhost"
  name: "contful_ent"
`

func TestLoadMetricsPortFromFile(t *testing.T) {
	t.Run("未配置时用默认 9090", func(t *testing.T) {
		dir := writeTempConfig(t, baseConsoleConfig)
		cfg, err := Load(dir)
		if err != nil {
			t.Fatalf("Load 失败: %v", err)
		}
		if cfg.Server.MetricsPort != DefaultMetricsPort {
			t.Fatalf("metrics_port = %q, want %q", cfg.Server.MetricsPort, DefaultMetricsPort)
		}
		if cfg.Server.MetricsHost != DefaultMetricsHost {
			t.Fatalf("metrics_host = %q, want %q", cfg.Server.MetricsHost, DefaultMetricsHost)
		}
	})

	t.Run("显式端口生效", func(t *testing.T) {
		dir := writeTempConfig(t, baseConsoleConfig+"server:\n  metrics_port: \"9101\"\n  metrics_host: \"0.0.0.0\"\n")
		cfg, err := Load(dir)
		if err != nil {
			t.Fatalf("Load 失败: %v", err)
		}
		if cfg.Server.MetricsPort != "9101" {
			t.Fatalf("metrics_port = %q, want 9101", cfg.Server.MetricsPort)
		}
		if cfg.Server.MetricsHost != "0.0.0.0" {
			t.Fatalf("metrics_host = %q, want 0.0.0.0", cfg.Server.MetricsHost)
		}
	})

	t.Run("空串 = 关闭（不被默认值兜底）", func(t *testing.T) {
		dir := writeTempConfig(t, baseConsoleConfig+"server:\n  metrics_port: \"\"\n")
		cfg, err := Load(dir)
		if err != nil {
			t.Fatalf("Load 失败: %v", err)
		}
		if cfg.Server.MetricsPort != "" {
			t.Fatalf("metrics_port = %q, want 空串（关闭）", cfg.Server.MetricsPort)
		}
	})

	t.Run("0 = 关闭", func(t *testing.T) {
		dir := writeTempConfig(t, baseConsoleConfig+"server:\n  metrics_port: 0\n")
		cfg, err := Load(dir)
		if err != nil {
			t.Fatalf("Load 失败: %v", err)
		}
		if cfg.Server.MetricsPort != "0" {
			t.Fatalf("metrics_port = %q, want \"0\"（关闭）", cfg.Server.MetricsPort)
		}
	})
}

// TestShippedConsoleYAMLHasMetricsConfig 守仓库里那份 conf/console.yaml：
// 示例配置本身必须能被解析，且默认值就是「仅监听回环地址」的安全默认。
func TestShippedConsoleYAMLHasMetricsConfig(t *testing.T) {
	confDir := filepath.Join("..", "..", "..", "conf")
	if _, err := os.Stat(filepath.Join(confDir, "console.yaml")); err != nil {
		t.Skipf("未找到 conf/console.yaml，跳过: %v", err)
	}
	cfg, err := Load(confDir)
	if err != nil {
		t.Fatalf("加载 conf/console.yaml 失败: %v", err)
	}
	if cfg.Server.MetricsPort != DefaultMetricsPort {
		t.Fatalf("conf/console.yaml 的 server.metrics_port = %q, want %q", cfg.Server.MetricsPort, DefaultMetricsPort)
	}
	if cfg.Server.MetricsHost != DefaultMetricsHost {
		t.Fatalf("conf/console.yaml 的 server.metrics_host = %q, want %q（默认不得对外暴露）",
			cfg.Server.MetricsHost, DefaultMetricsHost)
	}
}
