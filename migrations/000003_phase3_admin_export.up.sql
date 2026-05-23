CREATE TABLE system_settings (
    config_key VARCHAR(128) PRIMARY KEY,
    config_value JSONB NOT NULL,
    version INT NOT NULL DEFAULT 1,
    description TEXT NOT NULL DEFAULT '',
    updated_by UUID REFERENCES users(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE export_download_tokens (
    token_hash VARCHAR(64) PRIMARY KEY,
    export_task_id UUID NOT NULL REFERENCES export_tasks(id) ON DELETE CASCADE,
    expires_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_export_tasks_status_created
    ON export_tasks(status, created_at);

CREATE INDEX idx_export_tasks_creator_created
    ON export_tasks(creator_id, created_at DESC);

CREATE INDEX idx_export_download_tokens_task
    ON export_download_tokens(export_task_id);

INSERT INTO system_settings (config_key, config_value, description)
VALUES
    ('export.max_rows', '100000'::jsonb, '单个导出任务最多允许导出的行数'),
    ('export.max_range_days', '366'::jsonb, '导出任务允许选择的最大日期范围天数'),
    ('export.task_timeout_seconds', '1800'::jsonb, '单个导出任务允许运行的最长秒数'),
    ('admin.rate_limit_per_minute', '120'::jsonb, '每个管理员账号每分钟允许的通用 Admin API 请求数'),
    ('web.session_timeout_minutes', '1440'::jsonb, 'Web 控制台新登录会话的有效分钟数');
