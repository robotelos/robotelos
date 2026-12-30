-- Standing goals (epic #592): a goal that is not achieved once but kept, a persistent goal with a schedule.
--
--   * A standing goal is never a run and never ACHIEVED. It has a text (what each slot asks for), a period, a horizon, a budget and
--     two policies: what to do about slots that came due while nothing could act (catch_up) and about a slot that falls due while the
--     one before it is still working (overlap).
--   * Each slot is decided once, by the pair (standing_id, slot): the row says what was decided (a run was made, or why none was) and
--     names the run. The decision and the advance of the schedule are one transaction, so a crash leaves nothing half done and two
--     engines cannot make two runs for one slot.
--   * A slot's run is an ordinary run, planned and admitted as any other. It counts toward the open work of its conversation.

CREATE TABLE IF NOT EXISTS robotelos_standing_goals (
    standing_id text PRIMARY KEY,
    account_id text NOT NULL,
    conversation_id text NOT NULL,
    agent_id text NOT NULL DEFAULT '',
    request json NOT NULL,          -- the request of each slot: text, origin
    every_seconds integer NOT NULL CHECK (every_seconds BETWEEN 1 AND 34560000),
    next_slot_at timestamptz NOT NULL,
    next_slot bigint NOT NULL DEFAULT 1 CHECK (next_slot >= 1),
    until_at timestamptz NOT NULL,
    CONSTRAINT standing_horizon CHECK (until_at <= created_at + interval '401 days'),
    max_slots integer NOT NULL DEFAULT 0 CHECK (max_slots >= 0), -- the budget: runs that may be made; 0 is none set
    catch_up text NOT NULL DEFAULT 'latest' CHECK (catch_up IN ('latest', 'all')),
    overlap text NOT NULL DEFAULT 'skip' CHECK (overlap IN ('skip', 'queue')),
    status text NOT NULL DEFAULT 'ACTIVE' CHECK (status IN ('ACTIVE', 'PAUSED', 'ENDED')),
    end_reason text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS robotelos_standing_goals_due ON robotelos_standing_goals (next_slot_at) WHERE status = 'ACTIVE';

CREATE TABLE IF NOT EXISTS robotelos_standing_slots (
    standing_id text NOT NULL REFERENCES robotelos_standing_goals (standing_id),
    slot bigint NOT NULL CHECK (slot >= 1),
    account_id text NOT NULL,
    due_at timestamptz NOT NULL,
    decision text NOT NULL CHECK (decision IN ('SPAWNED', 'SKIPPED_CATCHUP', 'SKIPPED_OVERLAP', 'SKIPPED_FULL', 'SKIPPED_BUDGET')),
    run_id text,                    -- the run of the slot, when there is one
    decided_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (standing_id, slot)
);

GRANT SELECT, INSERT, UPDATE ON robotelos_standing_goals TO robotelos_engine;
GRANT SELECT, INSERT ON robotelos_standing_slots TO robotelos_engine;
GRANT SELECT, INSERT ON robotelos_standing_goals TO robotelos_app;
GRANT UPDATE (status, end_reason, updated_at) ON robotelos_standing_goals TO robotelos_app;
GRANT SELECT ON robotelos_standing_slots TO robotelos_app;

ALTER TABLE robotelos_standing_goals ENABLE ROW LEVEL SECURITY;
ALTER TABLE robotelos_standing_goals FORCE ROW LEVEL SECURITY;
ALTER TABLE robotelos_standing_slots ENABLE ROW LEVEL SECURITY;
ALTER TABLE robotelos_standing_slots FORCE ROW LEVEL SECURITY;

DROP POLICY IF EXISTS engine_all ON robotelos_standing_goals;
CREATE POLICY engine_all ON robotelos_standing_goals FOR ALL TO robotelos_engine USING (true) WITH CHECK (true);
DROP POLICY IF EXISTS account_isolation ON robotelos_standing_goals;
CREATE POLICY account_isolation ON robotelos_standing_goals FOR ALL TO robotelos_app
    USING (account_id = (SELECT NULLIF(current_setting('robotelos.account_id', true), '')))
    WITH CHECK (account_id = (SELECT NULLIF(current_setting('robotelos.account_id', true), '')));

DROP POLICY IF EXISTS engine_all ON robotelos_standing_slots;
CREATE POLICY engine_all ON robotelos_standing_slots FOR ALL TO robotelos_engine USING (true) WITH CHECK (true);
DROP POLICY IF EXISTS account_isolation ON robotelos_standing_slots;
CREATE POLICY account_isolation ON robotelos_standing_slots FOR SELECT TO robotelos_app
    USING (account_id = (SELECT NULLIF(current_setting('robotelos.account_id', true), '')));
