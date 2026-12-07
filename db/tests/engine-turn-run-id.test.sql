-- pgTAP: an agent turn keeps the load run id of the command that queued it, empty when
-- there was none (migration 20261207100000).

BEGIN;

SELECT plan(4);

SELECT has_column('robotelos_agent_turns', 'run_id');
SELECT col_type_is('robotelos_agent_turns', 'run_id', 'text');
SELECT col_not_null('robotelos_agent_turns', 'run_id');
SELECT col_default_is('robotelos_agent_turns', 'run_id', '', 'a command without a run id leaves it empty');

SELECT * FROM finish();

ROLLBACK;
