# Contful Enterprise — Grafana 监控面板

配套 `GET /metrics` Prometheus 端点，提供 5 个监控分组共 19 个面板。

## 快速导入

1. Grafana → Dashboards → Import → Upload JSON file
2. 选择 `contful-enterprise-dashboard.json`
3. 选择 Prometheus 数据源

## 面板分组

| 分组 | 面板数 | 指标 |
|------|--------|------|
| 概览 | 4 | 运行时间、QPS、错误率、总请求数 |
| HTTP 请求 | 2 | 状态码分布趋势 (2xx/4xx/5xx) |
| 数据库连接池 | 5 | 打开/使用中/空闲连接、等待次数、趋势图 |
| 排期调度 | 5 | 执行次数、已发布/下架/跳过/错误、趋势图 |
| 业务指标 | 3 | 内容发布量、API 调用量、趋势图 |

## Prometheus 配置

> ⚠️ **v1.9.4 起 `/metrics` 在独立端口（默认 `127.0.0.1:9090`）**，不再挂在主端口
> （Admin API `:9080` / Open API `:8080`）上。下面的 targets 已按独立端口写。
> Prometheus 与 Contful 不在同机 / 同 Pod 时，被抓一方需设
> `server.metrics_host: "0.0.0.0"`（默认仅回环地址），并用网络策略限制来源
> —— 该端点没有鉴权。详见 `doc/prometheus-monitoring.md`。

```yaml
scrape_configs:
  - job_name: 'contful-admin'
    scrape_interval: 30s
    static_configs:
      - targets: ['localhost:9090']
    metrics_path: '/metrics'

  - job_name: 'contful-openapi'
    scrape_interval: 30s
    static_configs:
      # admin 与 openapi 同机部署时默认都监听 9090 → 需把 openapi 的
      # server.metrics_port 改成 9091；分机部署则两边都用默认 9090
      - targets: ['localhost:9091']
    metrics_path: '/metrics'
```
