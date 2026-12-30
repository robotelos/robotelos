-- Erasure of one owner's things (ADR 0066 decision 5, robotelos/robotelos#300).
--
--   * Before the retention command erases the things of an owner, it asks each open run of that owner to stop, with the ABANDON command
--     of a person's stop, and it waits for the standing goals of that owner to be ended.
--   * It may add ABANDON commands and no other, and it reads a few more columns.

GRANT SELECT (conversation_id, request) ON robotelos_engine_runs TO robotelos_retention;
GRANT SELECT (command_id, run_id, kind) ON robotelos_engine_commands TO robotelos_retention;
GRANT INSERT (command_id, account_id, conversation_id, run_id, kind) ON robotelos_engine_commands TO robotelos_retention;
GRANT SELECT (account_id, status, request) ON robotelos_standing_goals TO robotelos_retention;

DROP POLICY IF EXISTS retention_read ON robotelos_engine_commands;
CREATE POLICY retention_read ON robotelos_engine_commands FOR SELECT TO robotelos_retention USING (true);
DROP POLICY IF EXISTS retention_abandon ON robotelos_engine_commands;
CREATE POLICY retention_abandon ON robotelos_engine_commands FOR INSERT TO robotelos_retention WITH CHECK (kind = 'ABANDON');
DROP POLICY IF EXISTS retention_read ON robotelos_standing_goals;
CREATE POLICY retention_read ON robotelos_standing_goals FOR SELECT TO robotelos_retention USING (true);
