-- Runtime-owned first-slice tables. Commands, canonical execution projection,
-- accepted event facts, and dispatch intent are committed in one transaction.
CREATE TABLE IF NOT EXISTS robotelos_executions (
    tenant_id text NOT NULL,
    execution_id text NOT NULL,
    command_id text NOT NULL,
    request_hash bytea NOT NULL,
    agent_version_ref text NOT NULL,
    state text NOT NULL,
    result jsonb,
    outcome_certainty text NOT NULL DEFAULT 'KNOWN',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, execution_id),
    UNIQUE (tenant_id, command_id)
);

CREATE TABLE IF NOT EXISTS robotelos_execution_events (
    tenant_id text NOT NULL,
    execution_id text NOT NULL,
    sequence bigint NOT NULL,
    event_type text NOT NULL,
    payload jsonb NOT NULL,
    occurred_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, execution_id, sequence),
    FOREIGN KEY (tenant_id, execution_id)
        REFERENCES robotelos_executions (tenant_id, execution_id)
);

CREATE TABLE IF NOT EXISTS robotelos_dispatch_outbox (
    dispatch_id text PRIMARY KEY,
    tenant_id text NOT NULL,
    execution_id text NOT NULL,
    assignment jsonb NOT NULL,
    status text NOT NULL DEFAULT 'PENDING',
    claim_token text,
    lease_until timestamptz,
    claim_count integer NOT NULL DEFAULT 0,
    last_error text,
    created_at timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (tenant_id, execution_id)
        REFERENCES robotelos_executions (tenant_id, execution_id),
    UNIQUE (tenant_id, execution_id),
    CHECK (status IN ('PENDING', 'LEASED', 'COMPLETED', 'UNKNOWN'))
);

CREATE INDEX IF NOT EXISTS robotelos_dispatch_outbox_claim_idx
    ON robotelos_dispatch_outbox (created_at)
    WHERE status IN ('PENDING', 'LEASED');
