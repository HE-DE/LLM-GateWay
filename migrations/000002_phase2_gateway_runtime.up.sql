CREATE TABLE key_allowed_models (
    key_id UUID NOT NULL REFERENCES virtual_keys(id) ON DELETE CASCADE,
    model_id UUID NOT NULL REFERENCES models(id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (key_id, model_id)
);

CREATE TABLE budget_reservations (
    request_id VARCHAR(64) PRIMARY KEY,
    key_id UUID NOT NULL REFERENCES virtual_keys(id),
    user_id UUID NOT NULL REFERENCES users(id),
    reservations JSONB NOT NULL,
    estimated_tokens BIGINT NOT NULL DEFAULT 0,
    estimated_cost_micros BIGINT NOT NULL DEFAULT 0,
    actual_tokens BIGINT,
    actual_cost_micros BIGINT,
    status VARCHAR(16) NOT NULL DEFAULT 'reserved'
        CHECK (status IN ('reserved', 'finalized', 'cancelled')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_budget_reservations_status_created
    ON budget_reservations(status, created_at);

CREATE TABLE gateway_request_logs (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    request_id VARCHAR(64) NOT NULL,
    user_id UUID REFERENCES users(id),
    key_id UUID REFERENCES virtual_keys(id),
    provider_id UUID REFERENCES providers(id),
    model_id UUID REFERENCES models(id),
    status VARCHAR(16) NOT NULL
        CHECK (status IN ('rejected', 'error')),
    error_code VARCHAR(64) NOT NULL,
    http_status INT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_gateway_request_logs_created
    ON gateway_request_logs(created_at);

CREATE TABLE provider_health_events (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    provider_id UUID NOT NULL REFERENCES providers(id),
    old_state VARCHAR(16),
    new_state VARCHAR(16) NOT NULL
        CHECK (new_state IN ('closed', 'open', 'half_open')),
    reason VARCHAR(128) NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_provider_health_events_provider_created
    ON provider_health_events(provider_id, created_at);

CREATE TABLE usage_aggregation_marks (
    usage_id UUID NOT NULL,
    usage_created_at TIMESTAMPTZ NOT NULL,
    task_name VARCHAR(64) NOT NULL DEFAULT 'aggregator',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (usage_id, usage_created_at, task_name)
);
