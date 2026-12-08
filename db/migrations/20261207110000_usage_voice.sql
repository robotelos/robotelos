-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- Voice minutes (ADR 0041, slice S8). A finished voice call is a row of the usage outbox like a model call, with its length in
-- seconds and no tokens. The voice gateway writes it with its own role, which inserts into this table and does nothing else:
-- it cannot read a row, change one or reach any other table.

ALTER TABLE robotelos_usage_events ADD COLUMN IF NOT EXISTS voice_seconds bigint NOT NULL DEFAULT 0;

DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'robotelos_usage_events_voice_seconds_check' AND conrelid = 'robotelos_usage_events'::regclass) THEN
        ALTER TABLE robotelos_usage_events ADD CONSTRAINT robotelos_usage_events_voice_seconds_check CHECK (voice_seconds >= 0) NOT VALID;
        ALTER TABLE robotelos_usage_events VALIDATE CONSTRAINT robotelos_usage_events_voice_seconds_check;
    END IF;
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'robotelos_usage_events_voice_no_tokens_check' AND conrelid = 'robotelos_usage_events'::regclass) THEN
        ALTER TABLE robotelos_usage_events ADD CONSTRAINT robotelos_usage_events_voice_no_tokens_check
            CHECK (voice_seconds = 0 OR (input_tokens = 0 AND output_tokens = 0 AND cached_input_tokens = 0 AND reasoning_tokens = 0)) NOT VALID;
        ALTER TABLE robotelos_usage_events VALIDATE CONSTRAINT robotelos_usage_events_voice_no_tokens_check;
    END IF;
END
$$;

DO $$
BEGIN
    IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'robotelos_voice') THEN
        BEGIN
            CREATE ROLE robotelos_voice NOLOGIN NOSUPERUSER NOBYPASSRLS;
        EXCEPTION WHEN duplicate_object OR unique_violation THEN
            NULL; -- another migration created the role first (roles are cluster-wide)
        END;
    END IF;
END
$$;

DO $$
BEGIN
    EXECUTE format('GRANT USAGE ON SCHEMA %I TO robotelos_voice', current_schema());
END
$$;

GRANT INSERT ON robotelos_usage_events TO robotelos_voice;

-- A row is a voice call and nothing else (seconds, the voice provider and model, not yet reported), so this role cannot write a model
-- call. Its account is the one the session binds; the binding is stated by the caller, so the isolation between accounts rests on the
-- gateway's API token and on the fleet's grants, not on this policy.
DROP POLICY IF EXISTS voice_insert_own_account ON robotelos_usage_events;
CREATE POLICY voice_insert_own_account ON robotelos_usage_events FOR INSERT TO robotelos_voice
    WITH CHECK (account_id = (SELECT NULLIF(current_setting('robotelos.account_id', true), ''))
                AND voice_seconds > 0 AND provider = 'robotelos' AND model = 'voice-call' AND reported_at IS NULL);
