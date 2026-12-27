-- The things that capabilities make, and how they relate (ADR 0059, robotelos/robotelos#980).
--
--   * robotelos_things: what an action made in the world, such as a reservation, a ride or a reminder. The engine writes a row in the
--     transaction that records the Operation's result, from the capability's declaration (taskplanner.Thing) and the step's input and
--     result; a model writes none of it. A thing is identified by account, owner, source, type and the provider's identifier, and thing_id
--     is derived from these. The same result recorded again changes nothing. The values a thing keeps are rows of robotelos_facts with the
--     scope "resource" and the thing_id.
--   * run_id and op_key name the Operation that made it. There is no foreign key: a thing has a retention period of its own and may outlast
--     its run (ADR 0059, the owner's fourth answer).
--   * robotelos_thing_links: from_thing_id rests on to_thing_id. Nothing writes it yet (robotelos/robotelos#981). A link is ended and never
--     overwritten or deleted. Both ends belong to the same account and the same person, which the foreign keys enforce.
--   * robotelos_goal_effects.thing_id: the thing that the Operation of the effect made, also when another goal recorded that thing first.
--     NULL when no thing was kept. No foreign key, for the same reason.
--
-- Both tables hold personal data. Until retention and erasure are decided, the engine writes them for simulated data only
-- (engine.Config.KeepThings).

CREATE TABLE IF NOT EXISTS robotelos_things (
    thing_id text PRIMARY KEY CHECK (thing_id ~ '^thing_[0-9a-f]{32}$'),
    account_id text NOT NULL,
    owner_id text NOT NULL CHECK (owner_id <> ''),                          -- the principal of the run that made it
    agent_id text NOT NULL,                                                 -- the agent of that run, the only one that sees it; '' for none
    source text NOT NULL CHECK (octet_length(source) BETWEEN 1 AND 200),    -- the provider that issued external_id
    type text NOT NULL CHECK (type ~ '^[a-z][a-z0-9_]{0,62}$'),
    external_id text NOT NULL CHECK (octet_length(external_id) BETWEEN 1 AND 200),
    starts_at timestamptz,
    ends_at timestamptz,
    run_id text NOT NULL,
    op_key text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (account_id, owner_id, source, type, external_id),
    UNIQUE (account_id, owner_id, thing_id),                                -- what a link refers to
    CHECK (ends_at IS NULL OR ends_at >= starts_at),
    CHECK (ends_at IS NULL OR starts_at IS NOT NULL)
);

CREATE INDEX IF NOT EXISTS robotelos_things_reader ON robotelos_things (account_id, owner_id, agent_id, created_at DESC);
CREATE INDEX IF NOT EXISTS robotelos_things_operation ON robotelos_things (run_id, op_key);

CREATE TABLE IF NOT EXISTS robotelos_thing_links (
    account_id text NOT NULL,
    owner_id text NOT NULL,
    from_thing_id text NOT NULL,
    relation text NOT NULL CHECK (relation IN ('for', 'part_of', 'read_from')),
    to_thing_id text NOT NULL,
    basis text NOT NULL CHECK (basis IN ('declared', 'chosen', 'confirmed')), -- by the capability, by the model from a list, by the person
    run_id text NOT NULL,
    op_key text NOT NULL,
    began_at timestamptz NOT NULL DEFAULT now(),
    ended_at timestamptz,
    PRIMARY KEY (from_thing_id, relation, to_thing_id, began_at),
    FOREIGN KEY (account_id, owner_id, from_thing_id) REFERENCES robotelos_things (account_id, owner_id, thing_id),
    FOREIGN KEY (account_id, owner_id, to_thing_id) REFERENCES robotelos_things (account_id, owner_id, thing_id),
    CHECK (from_thing_id <> to_thing_id),
    CHECK (ended_at IS NULL OR ended_at >= began_at)
);

-- A relation holds once at a time, and what rests on a thing is found by it.
CREATE UNIQUE INDEX IF NOT EXISTS robotelos_thing_links_live ON robotelos_thing_links (from_thing_id, relation, to_thing_id) WHERE ended_at IS NULL;
CREATE INDEX IF NOT EXISTS robotelos_thing_links_rests_on ON robotelos_thing_links (to_thing_id) WHERE ended_at IS NULL;

ALTER TABLE robotelos_goal_effects ADD COLUMN IF NOT EXISTS thing_id text;

GRANT SELECT, INSERT ON robotelos_things TO robotelos_engine;
GRANT SELECT ON robotelos_things TO robotelos_app;
GRANT SELECT, INSERT, UPDATE (ended_at) ON robotelos_thing_links TO robotelos_engine;
GRANT SELECT ON robotelos_thing_links TO robotelos_app;

ALTER TABLE robotelos_things ENABLE ROW LEVEL SECURITY;
ALTER TABLE robotelos_things FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS engine_all ON robotelos_things;
CREATE POLICY engine_all ON robotelos_things FOR ALL TO robotelos_engine USING (true) WITH CHECK (true);
DROP POLICY IF EXISTS account_isolation ON robotelos_things;
CREATE POLICY account_isolation ON robotelos_things FOR SELECT TO robotelos_app
    USING (account_id = (SELECT NULLIF(current_setting('robotelos.account_id', true), '')));

ALTER TABLE robotelos_thing_links ENABLE ROW LEVEL SECURITY;
ALTER TABLE robotelos_thing_links FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS engine_all ON robotelos_thing_links;
CREATE POLICY engine_all ON robotelos_thing_links FOR ALL TO robotelos_engine USING (true) WITH CHECK (true);
DROP POLICY IF EXISTS account_isolation ON robotelos_thing_links;
CREATE POLICY account_isolation ON robotelos_thing_links FOR SELECT TO robotelos_app
    USING (account_id = (SELECT NULLIF(current_setting('robotelos.account_id', true), '')));
