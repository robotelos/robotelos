-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- The MCP mock's data in the control database (issue #296, slice 5a): an account's fixtures (what a tool answers to an
-- input), its events (after a number of calls to one tool, a second tool answers differently) and the lost answers the
-- mock has kept back (a call whose answer was "lost" is stored under its idempotency key, so that a retry with the same key
-- gets the stored answer). Fixtures and events are test data the account manages; lost answers are written by the mock only.
--
-- Who writes: robotelos_app with tests.manage manages fixtures and events and may delete lost answers (a test reset);
-- with tests.read it reads all three. It never inserts or changes a lost answer. robotelos_mcpmock is the mock's group:
-- it reads fixtures and events, updates only the counters of an event (calls, fired_at; the fired state is kept in the
-- database), claims a lost answer with INSERT ... ON CONFLICT (account_id, idempotency_key) DO NOTHING RETURNING, reads it,
-- and updates only its dropped_at. It never deletes, and the stored answer (input, result_text, is_error) stays as written.
-- robotelos_mcpmock is NOLOGIN; its login is created with `robotelos-migrate roles --role <login>=robotelos_mcpmock`.
--
-- Account scope: every policy binds to robotelos_account_id(), the GUC robotelos.account_id that the mock sets on its
-- connection or transaction. Nothing in the database ties a mock login to one account: the mock is trusted to set the
-- account of the call it serves, as the secret revoker is. Without the GUC it sees and writes nothing.
--
-- Matching: inputs are jsonb, and jsonb normalises numbers, so 1, 1.0 and 1e0 are equal here, while the in-memory
-- MemoryFixtures keeps a number as it was written (1 and 1.0 differ there). The same holds for the lost-answer rule "same
-- key, other input": an input that differs only in how a number is written is the same input here. jsonb also refuses a
-- NUL character (\u0000) in a string. An input of {} means a call without arguments; JSON null is refused, and an event
-- whose input is SQL NULL matches any input.
--
-- Platform account deletion (robotelos_platform_delete_account) counts every table with an account_id as owned, so an
-- account with rows here is refused until they are deleted. The pgTAP test shows this as a superuser; the function is
-- SECURITY DEFINER and these tables force row level security, so with a non-superuser owner the count may not see the
-- rows (the same open point as personas). The cascade below applies only once that check passed.
-- Additive and forward-only: this migration has no down migration.

DO $$
BEGIN
    IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'robotelos_mcpmock') THEN
        BEGIN
            CREATE ROLE robotelos_mcpmock NOLOGIN NOSUPERUSER NOBYPASSRLS;
        EXCEPTION WHEN duplicate_object OR unique_violation THEN
            NULL; -- another migration created the role first (roles are cluster-wide)
        END;
    END IF;
END
$$;

DO $$
BEGIN
    EXECUTE format('GRANT USAGE ON SCHEMA %I TO robotelos_mcpmock', current_schema());
END
$$;

CREATE TABLE IF NOT EXISTS mcp_mock_fixtures (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    account_id uuid NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    name text NOT NULL,
    tool text NOT NULL,
    input jsonb NOT NULL,
    behavior text NOT NULL,
    result_text text NOT NULL DEFAULT '',
    is_error boolean NOT NULL DEFAULT false,
    position integer NOT NULL DEFAULT 0,
    version integer NOT NULL DEFAULT 1,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT mcp_mock_fixtures_account_name_key UNIQUE (account_id, name),
    CONSTRAINT mcp_mock_fixtures_tool_valid CHECK (char_length(tool) BETWEEN 1 AND 128 AND tool ~ '^[A-Za-z0-9_.-]+$'),
    CONSTRAINT mcp_mock_fixtures_name_valid CHECK (char_length(name) BETWEEN 1 AND 128),
    CONSTRAINT mcp_mock_fixtures_input_not_null CHECK (jsonb_typeof(input) <> 'null'),
    CONSTRAINT mcp_mock_fixtures_behavior_valid CHECK (behavior IN ('result', 'refusal', 'lost_answer')),
    CONSTRAINT mcp_mock_fixtures_version_positive CHECK (version > 0)
);
-- First match wins: the fixtures of a tool in the order (position, id).
CREATE INDEX IF NOT EXISTS mcp_mock_fixtures_match_idx ON mcp_mock_fixtures (account_id, tool, position, id);

CREATE TABLE IF NOT EXISTS mcp_mock_events (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    account_id uuid NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    name text NOT NULL,
    tool text NOT NULL,
    input jsonb,
    after_calls integer NOT NULL DEFAULT 0,
    flips text NOT NULL,
    to_behavior text NOT NULL,
    to_text text NOT NULL DEFAULT '',
    to_is_error boolean NOT NULL DEFAULT false,
    calls integer NOT NULL DEFAULT 0,
    fired_at timestamptz,
    version integer NOT NULL DEFAULT 1,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT mcp_mock_events_account_name_key UNIQUE (account_id, name),
    CONSTRAINT mcp_mock_events_account_flips_key UNIQUE (account_id, flips),
    CONSTRAINT mcp_mock_events_tool_valid CHECK (char_length(tool) BETWEEN 1 AND 128 AND tool ~ '^[A-Za-z0-9_.-]+$'),
    CONSTRAINT mcp_mock_events_name_valid CHECK (char_length(name) BETWEEN 1 AND 128),
    CONSTRAINT mcp_mock_events_flips_valid CHECK (char_length(flips) BETWEEN 1 AND 128 AND flips ~ '^[A-Za-z0-9_.-]+$'),
    CONSTRAINT mcp_mock_events_flips_other_tool CHECK (flips <> tool),
    CONSTRAINT mcp_mock_events_input_not_null CHECK (input IS NULL OR jsonb_typeof(input) <> 'null'),
    CONSTRAINT mcp_mock_events_after_calls_valid CHECK (after_calls >= 0),
    CONSTRAINT mcp_mock_events_to_behavior_valid CHECK (to_behavior IN ('result', 'refusal')),
    CONSTRAINT mcp_mock_events_calls_valid CHECK (calls >= 0),
    CONSTRAINT mcp_mock_events_version_positive CHECK (version > 0)
);

CREATE TABLE IF NOT EXISTS mcp_mock_lost_answers (
    account_id uuid NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    idempotency_key text NOT NULL,
    tool text NOT NULL,
    input jsonb NOT NULL,
    result_text text NOT NULL,
    is_error boolean NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    dropped_at timestamptz,
    CONSTRAINT mcp_mock_lost_answers_pkey PRIMARY KEY (account_id, idempotency_key),
    CONSTRAINT mcp_mock_lost_answers_key_valid CHECK (char_length(idempotency_key) BETWEEN 1 AND 255),
    CONSTRAINT mcp_mock_lost_answers_tool_valid CHECK (char_length(tool) BETWEEN 1 AND 128 AND tool ~ '^[A-Za-z0-9_.-]+$'),
    CONSTRAINT mcp_mock_lost_answers_input_not_null CHECK (jsonb_typeof(input) <> 'null')
);

ALTER TABLE mcp_mock_fixtures ENABLE ROW LEVEL SECURITY;
ALTER TABLE mcp_mock_fixtures FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS mcp_mock_fixtures_select ON mcp_mock_fixtures;
CREATE POLICY mcp_mock_fixtures_select ON mcp_mock_fixtures FOR SELECT TO robotelos_app
    USING (account_id = robotelos_account_id() AND robotelos_has_permission(account_id, 'tests.read'));
DROP POLICY IF EXISTS mcp_mock_fixtures_insert ON mcp_mock_fixtures;
CREATE POLICY mcp_mock_fixtures_insert ON mcp_mock_fixtures FOR INSERT TO robotelos_app
    WITH CHECK (account_id = robotelos_account_id() AND robotelos_has_permission(account_id, 'tests.manage'));
DROP POLICY IF EXISTS mcp_mock_fixtures_update ON mcp_mock_fixtures;
CREATE POLICY mcp_mock_fixtures_update ON mcp_mock_fixtures FOR UPDATE TO robotelos_app
    USING (account_id = robotelos_account_id() AND robotelos_has_permission(account_id, 'tests.manage'))
    WITH CHECK (account_id = robotelos_account_id() AND robotelos_has_permission(account_id, 'tests.manage'));
DROP POLICY IF EXISTS mcp_mock_fixtures_delete ON mcp_mock_fixtures;
CREATE POLICY mcp_mock_fixtures_delete ON mcp_mock_fixtures FOR DELETE TO robotelos_app
    USING (account_id = robotelos_account_id() AND robotelos_has_permission(account_id, 'tests.manage'));
DROP POLICY IF EXISTS mcp_mock_fixtures_mock_select ON mcp_mock_fixtures;
CREATE POLICY mcp_mock_fixtures_mock_select ON mcp_mock_fixtures FOR SELECT TO robotelos_mcpmock
    USING (account_id = robotelos_account_id());

ALTER TABLE mcp_mock_events ENABLE ROW LEVEL SECURITY;
ALTER TABLE mcp_mock_events FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS mcp_mock_events_select ON mcp_mock_events;
CREATE POLICY mcp_mock_events_select ON mcp_mock_events FOR SELECT TO robotelos_app
    USING (account_id = robotelos_account_id() AND robotelos_has_permission(account_id, 'tests.read'));
DROP POLICY IF EXISTS mcp_mock_events_insert ON mcp_mock_events;
CREATE POLICY mcp_mock_events_insert ON mcp_mock_events FOR INSERT TO robotelos_app
    WITH CHECK (account_id = robotelos_account_id() AND robotelos_has_permission(account_id, 'tests.manage'));
DROP POLICY IF EXISTS mcp_mock_events_update ON mcp_mock_events;
CREATE POLICY mcp_mock_events_update ON mcp_mock_events FOR UPDATE TO robotelos_app
    USING (account_id = robotelos_account_id() AND robotelos_has_permission(account_id, 'tests.manage'))
    WITH CHECK (account_id = robotelos_account_id() AND robotelos_has_permission(account_id, 'tests.manage'));
DROP POLICY IF EXISTS mcp_mock_events_delete ON mcp_mock_events;
CREATE POLICY mcp_mock_events_delete ON mcp_mock_events FOR DELETE TO robotelos_app
    USING (account_id = robotelos_account_id() AND robotelos_has_permission(account_id, 'tests.manage'));
DROP POLICY IF EXISTS mcp_mock_events_mock_select ON mcp_mock_events;
CREATE POLICY mcp_mock_events_mock_select ON mcp_mock_events FOR SELECT TO robotelos_mcpmock
    USING (account_id = robotelos_account_id());
DROP POLICY IF EXISTS mcp_mock_events_mock_update ON mcp_mock_events;
CREATE POLICY mcp_mock_events_mock_update ON mcp_mock_events FOR UPDATE TO robotelos_mcpmock
    USING (account_id = robotelos_account_id())
    WITH CHECK (account_id = robotelos_account_id());

ALTER TABLE mcp_mock_lost_answers ENABLE ROW LEVEL SECURITY;
ALTER TABLE mcp_mock_lost_answers FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS mcp_mock_lost_answers_select ON mcp_mock_lost_answers;
CREATE POLICY mcp_mock_lost_answers_select ON mcp_mock_lost_answers FOR SELECT TO robotelos_app
    USING (account_id = robotelos_account_id() AND robotelos_has_permission(account_id, 'tests.read'));
DROP POLICY IF EXISTS mcp_mock_lost_answers_delete ON mcp_mock_lost_answers;
CREATE POLICY mcp_mock_lost_answers_delete ON mcp_mock_lost_answers FOR DELETE TO robotelos_app
    USING (account_id = robotelos_account_id() AND robotelos_has_permission(account_id, 'tests.manage'));
DROP POLICY IF EXISTS mcp_mock_lost_answers_mock_select ON mcp_mock_lost_answers;
CREATE POLICY mcp_mock_lost_answers_mock_select ON mcp_mock_lost_answers FOR SELECT TO robotelos_mcpmock
    USING (account_id = robotelos_account_id());
DROP POLICY IF EXISTS mcp_mock_lost_answers_mock_insert ON mcp_mock_lost_answers;
CREATE POLICY mcp_mock_lost_answers_mock_insert ON mcp_mock_lost_answers FOR INSERT TO robotelos_mcpmock
    WITH CHECK (account_id = robotelos_account_id());
DROP POLICY IF EXISTS mcp_mock_lost_answers_mock_update ON mcp_mock_lost_answers;
CREATE POLICY mcp_mock_lost_answers_mock_update ON mcp_mock_lost_answers FOR UPDATE TO robotelos_mcpmock
    USING (account_id = robotelos_account_id())
    WITH CHECK (account_id = robotelos_account_id());

REVOKE ALL ON mcp_mock_fixtures, mcp_mock_events, mcp_mock_lost_answers FROM PUBLIC;
GRANT SELECT, INSERT, UPDATE, DELETE ON mcp_mock_fixtures, mcp_mock_events TO robotelos_app;
GRANT SELECT, DELETE ON mcp_mock_lost_answers TO robotelos_app;
GRANT SELECT ON mcp_mock_fixtures, mcp_mock_events TO robotelos_mcpmock;
GRANT UPDATE (calls, fired_at) ON mcp_mock_events TO robotelos_mcpmock;
GRANT SELECT, INSERT ON mcp_mock_lost_answers TO robotelos_mcpmock;
GRANT UPDATE (dropped_at) ON mcp_mock_lost_answers TO robotelos_mcpmock;
