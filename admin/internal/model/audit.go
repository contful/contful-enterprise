// Copyright © 2026-present reepu.com
// SPDX-License-Identifier: Apache-2.0
package model

import (
	"encoding/json"
	"time"

	"github.com/contful/contful-enterprise/shared/uid"
)

// AuditLevel 审计日志级别
type AuditLevel string

const (
	AuditLevelDebug AuditLevel = "debug"
	AuditLevelInfo  AuditLevel = "info"
	AuditLevelWarn  AuditLevel = "warn"
	AuditLevelError AuditLevel = "error"
)

// AuditType 审计日志类型
type AuditType string

const (
	AuditTypeAuth    AuditType = "auth"
	AuditTypeContent AuditType = "content"
	AuditTypeMedia   AuditType = "media"
	AuditTypeSetting AuditType = "settings"
	AuditTypeUser    AuditType = "user"
	AuditTypeSystem  AuditType = "system"
)

// AnomalyType 异常类型
type AnomalyType string

const (
	AnomalyAbnormalLogin        AnomalyType = "abnormal_login"
	AnomalyHighFrequency        AnomalyType = "high_frequency"
	AnomalyPermissionEscalation AnomalyType = "permission_escalation"
	AnomalyTimeSeries           AnomalyType = "time_series_anomaly"
	AnomalyBehaviorDeviation    AnomalyType = "behavior_deviation"
)

// AnomalySeverity 异常严重程度
type AnomalySeverity string

const (
	SeverityLow      AnomalySeverity = "low"
	SeverityMedium   AnomalySeverity = "medium"
	SeverityHigh     AnomalySeverity = "high"
	SeverityCritical AnomalySeverity = "critical"
)

// AuditLog 审计日志
type AuditLog struct {
	ID             uid.UID         `json:"id" gorm:"primary_key;default:gen_random_uuid()"`
	SiteID         *uid.UID        `json:"site_id" gorm:"index"`
	UserID         *uid.UID        `json:"user_id" gorm:"index"`
	Action         string          `json:"action" gorm:"type:varchar(100);not null"`
	ResourceType   string          `json:"resource_type" gorm:"type:varchar(100)"`
	ResourceID     *uid.UID        `json:"resource_id" gorm:"type:uuid"`
	Level          AuditLevel      `json:"level" gorm:"type:audit_level;not null;default:'info'"`
	Category       AuditType       `json:"category" gorm:"type:audit_type;not null;index"`
	Details        string          `json:"details" gorm:"type:text"`
	IPAddress      string          `json:"ip_address" gorm:"type:inet"`
	UserAgent      string          `json:"user_agent" gorm:"type:text"`
	// 新增字段（企业版审计增强）
	RequestBody    *string         `json:"request_body,omitempty" gorm:"type:text"`
	ResponseStatus *int16          `json:"response_status,omitempty"`
	DurationMs     *int            `json:"duration_ms,omitempty"`
	SessionID      *string         `json:"session_id,omitempty" gorm:"type:varchar(64)"`
	GeoIPInfo      json.RawMessage `json:"geo_ip_info,omitempty" gorm:"type:jsonb"`
	CreatedTime    time.Time       `json:"created_time" gorm:"type:timestamptz;not null;default:now()"`
	DataSignature  string          `json:"data_signature" gorm:"type:varchar(128);not null;default:''"` // HMAC 防篡改签名

	// ── v1.9 操作主体（D6 / arch §4.2）──
	//
	// ActorType 主体类型：user（人）/ token（API Token）；DB 列 VARCHAR(16) NOT NULL DEFAULT 'user'，
	// 历史行由列默认值语义等价为 user，**无需回填**。
	ActorType ActorType `json:"actor_type" gorm:"type:varchar(16);not null;default:'user'"`
	// ActorID 主体 ID：user→contful_system_users.id / token→contful_tokens.id（历史行为 NULL）。
	ActorID *uid.UID `json:"actor_id" gorm:"type:uuid"`
}

func (AuditLog) TableName() string {
	return "contful_audit_logs"
}

// EffectiveActorID 主体 ID：新行取 actor_id，历史行（actor_id IS NULL）回落到 user_id。
//
// 等价于读取侧的 COALESCE(actor_id, user_id)（arch §4.2），但**不写成 SQL**：
// 只在 Go 侧取值，既有查询计划与 repository 一行不动。
//
// 两列都为 NULL（Token 无责任人且非历史行）时返回 nil —— 这是合法状态：
// actor_type='token' 的行主体看 actor_id 即可。
func (a *AuditLog) EffectiveActorID() *uid.UID {
	if a == nil {
		return nil
	}
	if a.ActorID != nil {
		id := *a.ActorID
		return &id
	}
	if a.UserID != nil {
		id := *a.UserID
		return &id
	}
	return nil
}

// AuditLogFilter 审计日志筛选条件
type AuditLogFilter struct {
	SiteID       *uid.UID
	UserID       *uid.UID
	Action       string
	ResourceType string
	Category     AuditType
	Level        AuditLevel
	StartTime    time.Time
	EndTime      time.Time
	// 新增高级查询字段
	Keyword      string   // 全文搜索关键词
	Combinator   string   // and / or（组合条件逻辑）
	TimePreset   string   // 1h / 24h / 7d（时间预设，与 StartTime/EndTime 互斥）
	Fields       []string // 导出字段选择
	ExportFormat string   // csv / xlsx / json
}

// AuditLogListResponse 审计日志列表响应
type AuditLogListResponse struct {
	Items    []AuditLog `json:"items"`
	Total    int64      `json:"total"`
	Page     int        `json:"page"`
	PageSize int        `json:"page_size"`
}
