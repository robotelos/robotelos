-- How long things are kept (ADR 0066, robotelos/robotelos#300).
--
--   * The retention command deletes a thing a period after it is over, with every link from or to it and its facts of the scope
--     "resource", in one statement. This is a limited exception to "do not delete data" (db/AGENTS.md).
--   * robotelos_retention may delete these rows and no other of these tables. To know what is still in use it reads a few columns of the
--     runs, the Operations, the goals and the effects, across accounts.

GRANT SELECT, DELETE ON robotelos_things, robotelos_thing_links, robotelos_facts TO robotelos_retention;
GRANT SELECT (run_id, account_id, status) ON robotelos_engine_runs TO robotelos_retention;
GRANT SELECT (run_id, account_id, input) ON robotelos_engine_operations TO robotelos_retention;
GRANT SELECT (goal_id, status) ON robotelos_goals TO robotelos_retention;
GRANT SELECT (account_id, goal_id, thing_id, valid_until, undone_at) ON robotelos_goal_effects TO robotelos_retention;

DROP POLICY IF EXISTS retention_all ON robotelos_things;
CREATE POLICY retention_all ON robotelos_things FOR ALL TO robotelos_retention USING (true) WITH CHECK (false);
DROP POLICY IF EXISTS retention_all ON robotelos_thing_links;
CREATE POLICY retention_all ON robotelos_thing_links FOR ALL TO robotelos_retention USING (true) WITH CHECK (false);
-- Only the values of things: a fact of an account, a person or a goal is not the retention command's to delete.
DROP POLICY IF EXISTS retention_resource ON robotelos_facts;
CREATE POLICY retention_resource ON robotelos_facts FOR ALL TO robotelos_retention
    USING (scope_kind = 'resource') WITH CHECK (false);

DO $$
DECLARE
    t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['robotelos_engine_runs', 'robotelos_engine_operations', 'robotelos_goals', 'robotelos_goal_effects']
    LOOP
        EXECUTE format('DROP POLICY IF EXISTS retention_read ON %I', t);
        EXECUTE format('CREATE POLICY retention_read ON %I FOR SELECT TO robotelos_retention USING (true)', t);
    END LOOP;
END
$$;

-- What is due, and every link of a thing, ended ones too.
CREATE INDEX IF NOT EXISTS robotelos_things_over ON robotelos_things ((COALESCE(ends_at, starts_at, created_at)));
CREATE INDEX IF NOT EXISTS robotelos_thing_links_to ON robotelos_thing_links (to_thing_id);
CREATE INDEX IF NOT EXISTS robotelos_goal_effects_thing ON robotelos_goal_effects (account_id, thing_id) WHERE thing_id IS NOT NULL;
