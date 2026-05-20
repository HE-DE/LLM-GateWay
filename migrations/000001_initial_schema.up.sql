CREATE EXTENSION IF NOT EXISTS "pgcrypto";

CREATE TABLE departments (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name VARCHAR(128) NOT NULL UNIQUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE users (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    username VARCHAR(64) NOT NULL UNIQUE,
    email VARCHAR(255) NOT NULL UNIQUE,
    password_hash VARCHAR(255) NOT NULL,
    display_name VARCHAR(128) NOT NULL DEFAULT '',
    department_id UUID REFERENCES departments(id),
    is_active BOOLEAN NOT NULL DEFAULT true,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at TIMESTAMPTZ
);

CREATE TABLE projects (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name VARCHAR(128) NOT NULL,
    department_id UUID NOT NULL REFERENCES departments(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE(name, department_id)
);

CREATE TABLE roles (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name VARCHAR(64) NOT NULL UNIQUE,
    description TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE user_roles (
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    role_id UUID NOT NULL REFERENCES roles(id) ON DELETE CASCADE,
    PRIMARY KEY (user_id, role_id)
);

CREATE TABLE virtual_keys (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users(id),
    key_hash VARCHAR(64) NOT NULL UNIQUE,
    key_prefix VARCHAR(16) NOT NULL,
    name VARCHAR(128) NOT NULL,
    status VARCHAR(16) NOT NULL DEFAULT 'active'
        CHECK (status IN ('active', 'disabled', 'expired', 'revoked', 'rotating')),
    expires_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_virtual_keys_user_id ON virtual_keys(user_id);
CREATE INDEX idx_virtual_keys_key_hash ON virtual_keys(key_hash);

CREATE TABLE key_permissions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    key_id UUID NOT NULL REFERENCES virtual_keys(id) ON DELETE CASCADE,
    rpm_limit INT NOT NULL DEFAULT 60,
    tpm_limit INT NOT NULL DEFAULT 100000,
    max_concurrent INT NOT NULL DEFAULT 5,
    max_output_tokens INT NOT NULL DEFAULT 8192,
    allow_streaming BOOLEAN NOT NULL DEFAULT true,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE providers (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name VARCHAR(64) NOT NULL UNIQUE,
    provider_type VARCHAR(32) NOT NULL DEFAULT 'deepseek',
    base_url VARCHAR(255) NOT NULL,
    api_key_encrypted TEXT NOT NULL,
    is_enabled BOOLEAN NOT NULL DEFAULT true,
    circuit_state VARCHAR(16) NOT NULL DEFAULT 'closed'
        CHECK (circuit_state IN ('closed', 'open', 'half_open')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE models (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    provider_id UUID NOT NULL REFERENCES providers(id),
    platform_name VARCHAR(64) NOT NULL UNIQUE,
    upstream_name VARCHAR(64) NOT NULL,
    is_enabled BOOLEAN NOT NULL DEFAULT true,
    max_context_tokens INT NOT NULL DEFAULT 65536,
    max_output_tokens INT NOT NULL DEFAULT 8192,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE model_prices (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    model_id UUID NOT NULL REFERENCES models(id),
    input_price_per_1k DECIMAL NOT NULL,
    output_price_per_1k DECIMAL NOT NULL,
    cache_hit_price_per_1k DECIMAL,
    cache_miss_price_per_1k DECIMAL,
    currency VARCHAR(8) NOT NULL DEFAULT 'CNY',
    effective_from TIMESTAMPTZ NOT NULL,
    effective_until TIMESTAMPTZ,
    version INT NOT NULL DEFAULT 1,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE budget_policies (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name VARCHAR(128) NOT NULL,
    target_type VARCHAR(32) NOT NULL
        CHECK (target_type IN ('key', 'user', 'department', 'project', 'model', 'global')),
    target_id UUID,
    budget_type VARCHAR(16) NOT NULL
        CHECK (budget_type IN ('daily', 'monthly', 'yearly', 'total')),
    limit_currency DECIMAL,
    limit_tokens BIGINT,
    action_on_exceed VARCHAR(16) NOT NULL DEFAULT 'block'
        CHECK (action_on_exceed IN ('block', 'alert_only', 'reduce_rate')),
    is_active BOOLEAN NOT NULL DEFAULT true,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE usage_events (
    id UUID NOT NULL DEFAULT gen_random_uuid(),
    request_id VARCHAR(64) NOT NULL,
    user_id UUID NOT NULL REFERENCES users(id),
    key_id UUID NOT NULL REFERENCES virtual_keys(id),
    provider_id UUID NOT NULL REFERENCES providers(id),
    model_id UUID NOT NULL REFERENCES models(id),
    request_status VARCHAR(16) NOT NULL
        CHECK (request_status IN ('success', 'error', 'interrupted', 'timeout', 'rejected')),
    error_type VARCHAR(32),
    input_tokens INT NOT NULL DEFAULT 0,
    output_tokens INT NOT NULL DEFAULT 0,
    total_tokens INT NOT NULL DEFAULT 0,
    cache_hit_input_tokens INT NOT NULL DEFAULT 0,
    cache_miss_input_tokens INT NOT NULL DEFAULT 0,
    upstream_cost DECIMAL NOT NULL DEFAULT 0,
    internal_cost DECIMAL NOT NULL DEFAULT 0,
    currency VARCHAR(8) NOT NULL DEFAULT 'CNY',
    latency_ms INT NOT NULL DEFAULT 0,
    first_token_latency_ms INT,
    usage_source VARCHAR(16) NOT NULL DEFAULT 'upstream'
        CHECK (usage_source IN ('upstream', 'estimated', 'manual')),
    is_estimated BOOLEAN NOT NULL DEFAULT false,
    reconciliation_status VARCHAR(16) NOT NULL DEFAULT 'pending'
        CHECK (reconciliation_status IN ('pending', 'completed', 'skipped')),
    is_streaming BOOLEAN NOT NULL DEFAULT false,
    stream_interrupted BOOLEAN NOT NULL DEFAULT false,
    prompt_content TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
) PARTITION BY RANGE (created_at);

ALTER TABLE usage_events ADD PRIMARY KEY (id, created_at);

CREATE INDEX idx_usage_events_user_created ON usage_events(user_id, created_at);
CREATE INDEX idx_usage_events_key_created ON usage_events(key_id, created_at);
CREATE INDEX idx_usage_events_recon ON usage_events(reconciliation_status, created_at);
CREATE UNIQUE INDEX idx_usage_events_request_id_created_at ON usage_events(request_id, created_at);

CREATE TABLE daily_aggregates (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    date DATE NOT NULL,
    user_id UUID NOT NULL REFERENCES users(id),
    key_id UUID NOT NULL REFERENCES virtual_keys(id),
    model_id UUID NOT NULL REFERENCES models(id),
    provider_id UUID NOT NULL REFERENCES providers(id),
    request_count INT NOT NULL DEFAULT 0,
    success_count INT NOT NULL DEFAULT 0,
    error_count INT NOT NULL DEFAULT 0,
    input_tokens BIGINT NOT NULL DEFAULT 0,
    output_tokens BIGINT NOT NULL DEFAULT 0,
    total_tokens BIGINT NOT NULL DEFAULT 0,
    upstream_cost DECIMAL NOT NULL DEFAULT 0,
    internal_cost DECIMAL NOT NULL DEFAULT 0,
    avg_latency_ms INT NOT NULL DEFAULT 0,
    estimated_count INT NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE(date, user_id, key_id, model_id, provider_id)
);

CREATE TABLE audit_logs (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    actor_id UUID REFERENCES users(id),
    action VARCHAR(64) NOT NULL,
    target_type VARCHAR(32) NOT NULL,
    target_id UUID,
    detail JSONB,
    ip_address INET,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_audit_logs_created ON audit_logs(created_at);
CREATE INDEX idx_audit_logs_actor ON audit_logs(actor_id, created_at);

CREATE TABLE export_tasks (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    creator_id UUID NOT NULL REFERENCES users(id),
    status VARCHAR(16) NOT NULL DEFAULT 'pending'
        CHECK (status IN ('pending', 'running', 'success', 'failed', 'cancelled', 'expired')),
    file_path TEXT,
    file_size_bytes BIGINT,
    record_count INT,
    error_message TEXT,
    params JSONB NOT NULL,
    heartbeat_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE config_changes (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    actor_id UUID REFERENCES users(id),
    config_key VARCHAR(128) NOT NULL,
    old_value TEXT,
    new_value TEXT,
    reason TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE worker_watermarks (
    task_name VARCHAR(64) PRIMARY KEY,
    last_processed_key TEXT NOT NULL DEFAULT '',
    last_heartbeat_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Create initial partition for current month
DO $$
DECLARE
    start_date date := date_trunc('month', now())::date;
    end_date date := (date_trunc('month', now()) + interval '1 month')::date;
    partition_name text;
BEGIN
    WHILE start_date < end_date LOOP
        partition_name := 'usage_events_' || to_char(start_date, 'YYYYMMDD');
        EXECUTE format(
            'CREATE TABLE IF NOT EXISTS %I PARTITION OF usage_events
             FOR VALUES FROM (%L) TO (%L)',
            partition_name,
            start_date,
            start_date + interval '1 day'
        );
        start_date := start_date + interval '1 day';
    END LOOP;
END $$;

INSERT INTO roles (name, description) VALUES
    ('super_admin', 'Full system administrator'),
    ('admin', 'Administrator'),
    ('user', 'Regular user')
ON CONFLICT (name) DO NOTHING;
