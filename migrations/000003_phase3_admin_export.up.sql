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
    ('export.max_rows', '100000'::jsonb, 'Maximum rows per export task'),
    ('export.max_range_days', '366'::jsonb, 'Maximum date range for export tasks'),
    ('export.task_timeout_seconds', '1800'::jsonb, 'Maximum running time for one export task'),
    ('admin.rate_limit_per_minute', '120'::jsonb, 'Default per-admin request limit'),
    ('web.session_timeout_minutes', '1440'::jsonb, 'Web console session timeout');
