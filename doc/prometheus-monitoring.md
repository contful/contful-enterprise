# Prometheus + Grafana 监控配置指南

> 版本: v1.9.4 | 企业版专属功能

Contful 企业版的 Admin API 和 Open API 均暴露 `GET /metrics` 端点，输出 Prometheus 标准格式，无需认证。

> ⚠️ **v1.9.4 起 `/metrics` 在独立端口上**（默认 `127.0.0.1:9090`），
> **不再**挂在主端口（Admin API `:9080` / Open API `:8080`）上。
> 升级后请把下面 scrape 配置里的 `9080` / `8080` 改成 `9090`。

---

## 1. 架构

```
┌─────────────┐  业务流量   ←  :9080 / :8080（主端口，不暴露 /metrics）
│  Admin API  │
└──────┬──────┘
       │ 独立 metrics http.Server
       │ 127.0.0.1:9090/metrics   （默认仅回环地址，不对外暴露）
┌──────▼──────┐     scrape /metrics      ┌──────────────┐
│  Admin API  │◄─────────────────────────│  Prometheus  │
│ metrics :9090│                         │  :9090 *     │
└─────────────┘                          └──────┬───────┘
                                               │ query
┌─────────────┐     scrape /metrics      ┌──────▼───────┐
│  Open API   │◄─────────────────────────│   Grafana    │
│ metrics :9090│                         │   :3000      │
└─────────────┘                          └──────────────┘
```

\* Prometheus 自己的 `:9090` 与 Contful 的指标端口默认都是 `9090`，
**同机部署会撞端口**，请改其中一个（例：`server.metrics_port: "9091"`）。

### 1.1 独立指标端口配置

| 配置项 | 环境变量 | 默认值 | 说明 |
| --- | --- | --- | --- |
| `server.metrics_host` | `METRICS_HOST` | `127.0.0.1` | 默认只监听回环地址（不对外暴露）；跨主机 / K8s 抓取改成 `0.0.0.0` |
| `server.metrics_port` | `METRICS_PORT` | `9090` | `""` 或 `"0"` = **关闭**独立指标端口（`/metrics` 完全不可用） |

- 独立端口**只**注册 `GET /metrics`（无鉴权、无安全头 —— 纯指标文本；其它路径 404）。
- 该端点**没有鉴权**：把 `metrics_host` 改成 `0.0.0.0` 后，请用
  K8s NetworkPolicy / 安全组把 `9090` 的来源限制到抓取方。
- 指标端口启动失败（端口被占用等）**不影响主服务**，只记 `error` 日志。
- `metrics_port` 与主 `server.port` 相同 → 启动时打 `warn`，不 fatal。

```yaml
# conf/console.yaml（openapi.yaml 同名同默认）
server:
  port: 9080
  metrics_host: "127.0.0.1"   # 跨主机抓取改 "0.0.0.0"（并限网络来源）
  metrics_port: "9090"        # 空或 0 = 关闭
```

---

## 2. 指标清单

### Admin API (metrics 端口 :9090)

| 类别 | 指标 | 类型 |
|------|------|------|
| 运行 | `contful_uptime_seconds` | gauge |
| HTTP | `contful_http_requests_total` / `2xx` / `4xx` / `5xx` | counter |
| DB | `contful_db_pool_open_connections` / `in_use` / `idle` / `wait_count` / `max_idle_closed` | gauge+counter |
| 排期 | `contful_schedule_runs_total` / `published_total` / `unpublished_total` / `skipped_total` / `errors_total` | counter |
| 业务 | `contful_content_published_total` / `contful_api_token_calls_total` | counter |

### Open API (:8080)

| 类别 | 指标 | 类型 |
|------|------|------|
| 运行 | `contful_uptime_seconds` | gauge |
| HTTP | `contful_http_requests_total` / `2xx` / `4xx` / `5xx` | counter |
| DB | `contful_db_pool_open_connections` / `in_use` / `idle` / `wait_count` / `max_idle_closed` | gauge+counter |

---

## 3. Prometheus 配置

### 3.1 安装 Prometheus

```bash
# Docker
docker run -d --name prometheus -p 9090:9090 \
  -v /opt/prometheus/prometheus.yml:/etc/prometheus/prometheus.yml \
  prom/prometheus
```

### 3.2 scrape 配置

```yaml
# /opt/prometheus/prometheus.yml
global:
  scrape_interval: 30s
  evaluation_interval: 30s

scrape_configs:
  - job_name: 'contful-admin'
    scrape_interval: 30s
    metrics_path: '/metrics'
    static_configs:
      # v1.9.4：指标在独立端口（默认 9090），不再是 9080
      - targets: ['localhost:9090']
        labels:
          service: 'admin'

  - job_name: 'contful-openapi'
    scrape_interval: 30s
    metrics_path: '/metrics'
    static_configs:
      # v1.9.4：同上；若把 openapi 的 metrics_port 改成了 9091，这里也要跟着改
      - targets: ['openapi-1:9090', 'openapi-2:9090', 'openapi-3:9090']
        labels:
          service: 'openapi'
```

> 💡 OpenAPI 如有多个副本，在 `targets` 中添加所有实例地址（每台都跑独立指标端口）。
>
> 💡 Prometheus 与 Contful 不在同一台机器 / 同一个 Pod 时：被抓的一侧必须把
> `server.metrics_host` 设成 `0.0.0.0`（默认 `127.0.0.1` 只有本机能连），
> 并用 NetworkPolicy / 安全组限制 `9090` 的来源 —— 该端点**没有鉴权**。

### 3.3 验证

```bash
# 手动测试指标端点（v1.9.4 起是独立端口 9090，不是主端口）
curl http://localhost:9090/metrics

# 主端口上已经没有 /metrics 了（应返回 404）
curl -o /dev/null -w '%{http_code}\n' http://localhost:9080/metrics

# 检查 Prometheus targets
curl http://localhost:9090/api/v1/targets | grep contful
```

---

## 4. Grafana 配置

### 4.1 安装 Grafana

```bash
docker run -d --name grafana -p 3000:3000 grafana/grafana
```

### 4.2 添加数据源

1. 登录 Grafana → Connections → Data Sources → Add → Prometheus
2. URL: `http://prometheus:9090`（或宿主机 `http://localhost:9090`）
3. Save & Test

### 4.3 导入面板

1. Dashboards → Import → Upload JSON file
2. 选择 `grafana/contful-enterprise-dashboard.json`
3. 选择 Prometheus 数据源 → Import

---

## 5. Docker Compose 一键部署

```yaml
# docker-compose.monitoring.yaml
services:
  prometheus:
    image: prom/prometheus
    container_name: contful-prometheus
    ports:
      - "9090:9090"
    volumes:
      - ./prometheus.yml:/etc/prometheus/prometheus.yml
    command:
      - '--config.file=/etc/prometheus/prometheus.yml'

  grafana:
    image: grafana/grafana
    container_name: contful-grafana
    ports:
      - "3000:3000"
    environment:
      - GF_SECURITY_ADMIN_PASSWORD=admin
```

```bash
docker compose -f docker-compose.monitoring.yaml up -d
```

---

## 6. 报警规则（示例）

```yaml
# prometheus-rules.yml
groups:
  - name: contful
    rules:
      - alert: HighErrorRate
        expr: rate(contful_http_requests_5xx[5m]) / rate(contful_http_requests_total[5m]) > 0.05
        for: 5m
        labels:
          severity: critical
        annotations:
          summary: "Contful 错误率超过 5%"

      - alert: DBPoolExhausted
        expr: contful_db_pool_wait_count > 0
        for: 1m
        labels:
          severity: warning
        annotations:
          summary: "数据库连接池出现等待"

      - alert: ScheduleErrors
        expr: rate(contful_schedule_errors_total[5m]) > 0
        for: 5m
        labels:
          severity: warning
        annotations:
          summary: "排期调度器出现执行错误"
```

---

## 7. 常见问题

**Q: /metrics 返回空？**

检查服务是否为企业版（社区版无此端点），确认 `admin/internal/metrics/` 包已编译。

**Q: 主端口 9080/8080 上 /metrics 是 404？（v1.9.4 起正常）**

v1.9.4 把 `/metrics` 搬到了独立端口（默认 `127.0.0.1:9090`），主端口不再暴露 —— 这是修复：
原先它在对外端口上、且没有鉴权。改抓 `http://<host>:9090/metrics` 即可。

**Q: 9090 连不上 / connection refused？**

1. 默认只监听回环地址。Prometheus 在别的机器 / Pod 时必须设
   `server.metrics_host: "0.0.0.0"`（或 `METRICS_HOST=0.0.0.0`）。
2. 容器部署时还要放开端口映射（docker-compose 里是**注释状态**的 `"9090:9090"`）。
3. 检查是不是被配置关掉了：`server.metrics_port: ""` / `"0"` = 关闭，
   启动日志会打 `metrics server disabled (...) ; /metrics is not exposed`。
4. 端口被占用时启动日志会打
   `metrics server failed to start; continuing without /metrics (port may be in use by the
   sibling service or another process; set server.metrics_port to change it)`
   （主服务不受影响）。admin 与 openapi 同机跑时两者默认都是 9090，改其中一个即可。
5. `metrics_port` 与主 `server.port` 相同 → 启动日志会打
   `metrics port conflicts with main server port`。

**Q: 指标数据不更新？**

Prometheus 默认 30s 抓取一次，刷新 Grafana 面板或等待下一个抓取周期。

**Q: 如何自定义抓取间隔？**

修改 `prometheus.yml` 中 `scrape_interval` 值（建议 ≥ 15s）。Contful `/metrics` 端点无性能开销，可以更频繁抓取。
