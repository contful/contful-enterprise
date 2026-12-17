-- =============================================================================
-- Contful Enterprise DM8 升级脚本 v1.9.0 — API Token 权限范围（scopes）+ 审计操作主体（actor）
-- =============================================================================
-- 用法: 以 CONTFUL_ENT 身份执行
--
-- 对应 PostgreSQL 版：db/upgrade_v1.9.0_token_scopes.sql
--
-- 幂等：可重复执行（每步用 EXECUTE IMMEDIATE + EXCEPTION WHEN OTHERS THEN NULL
--       包住，列/索引已存在时静默跳过 —— 与 upgrade_v1.4.0_webhook_dm.sql 同一写法）。
--
-- 全新安装不需要本脚本，init_dm.sql 已包含同样两列与索引。
--
-- ⚠️ 本脚本**刻意不写任何 UPDATE**（与 PG 版同样的两个阻断点）：
--   1) contful_tokens 上的 updated_time 由应用层/默认值维护，批量 UPDATE 会把
--      全表 updated_time 刷成迁移时间；
--   2) contful_audit_logs 是防篡改表，任何 UPDATE 都是语义违规。
--   两列的 DEFAULT 已经完成历史行回填：
--     - scopes 默认 ["read"]（最小权限，存量 Token 立刻可读）
--     - actor_type 默认 'user'（历史行语义等价于「人操作」），actor_id 保持 NULL，
--       读取侧按 COALESCE(actor_id, user_id) 语义读即可。
--
-- 达梦无 JSONB：scopes 用 CLOB 存 JSON 数组文本，读写由应用层 StringArray 处理。
-- =============================================================================

-- ---------------------------------------------------------------------------
-- ① contful_tokens.scopes
-- ---------------------------------------------------------------------------
BEGIN
  EXECUTE IMMEDIATE 'ALTER TABLE CONTFUL_ENT.contful_tokens ADD scopes CLOB DEFAULT ''["read"]''';
EXCEPTION WHEN OTHERS THEN NULL;
END;
/

COMMENT ON COLUMN CONTFUL_ENT.contful_tokens.scopes IS
    '[v1.9] 权限范围：read|write_draft|publish|delete|schema_write；写类自动含 read';

-- ---------------------------------------------------------------------------
-- ② contful_audit_logs.actor_type / actor_id
-- ---------------------------------------------------------------------------
BEGIN
  EXECUTE IMMEDIATE 'ALTER TABLE CONTFUL_ENT.contful_audit_logs ADD actor_type VARCHAR2(16) DEFAULT ''user'' NOT NULL';
EXCEPTION WHEN OTHERS THEN NULL;
END;
/

BEGIN
  EXECUTE IMMEDIATE 'ALTER TABLE CONTFUL_ENT.contful_audit_logs ADD actor_id VARCHAR2(36)';
EXCEPTION WHEN OTHERS THEN NULL;
END;
/

COMMENT ON COLUMN CONTFUL_ENT.contful_audit_logs.actor_type IS
    '[v1.9] 操作主体类型：user | token';
COMMENT ON COLUMN CONTFUL_ENT.contful_audit_logs.actor_id IS
    '[v1.9] 操作主体 ID：user→contful_system_users.id / token→contful_tokens.id；NULL 见 user_id（历史行）';

-- ---------------------------------------------------------------------------
-- ③ 索引 idx_audit_actor（按操作主体查审计）
-- ---------------------------------------------------------------------------
BEGIN
  EXECUTE IMMEDIATE 'CREATE INDEX idx_audit_actor ON CONTFUL_ENT.contful_audit_logs(actor_type, actor_id)';
EXCEPTION WHEN OTHERS THEN NULL;
END;
/

COMMIT;
