-- pgTAP: approvals, a kind of wait, and the commands that decide them (migration 20261119090000).

BEGIN;

SELECT plan(14);

SELECT has_column('robotelos_engine_waits', 'fingerprint', 'an approval is for one fingerprint');
SELECT has_column('robotelos_engine_waits', 'node_key', 'and for one node of the tree');
SELECT has_index('robotelos_engine_waits', 'robotelos_engine_waits_one_open_approval', 'a run has at most one open approval per node');
SELECT has_column('robotelos_engine_commands', 'subject', 'a command can name what it is about');

INSERT INTO robotelos_engine_runs (run_id, account_id, conversation_id, request) VALUES ('r1', 'a', 'c', '{}');
INSERT INTO robotelos_engine_runs (run_id, account_id, conversation_id, request) VALUES ('r2', 'a', 'c', '{}');

SELECT lives_ok(
  $$ INSERT INTO robotelos_engine_waits (wait_id, account_id, conversation_id, run_id, kind, request, payload, asked, expires_at, node_key, fingerprint)
     VALUES ('w1', 'a', 'c', 'r1', 'APPROVAL', 'Book a taxi', '{"what":"a taxi"}', 1, now() + interval '30 minutes', 'await:ride', 'sha256:aa') $$,
  'an approval can be opened'
);
SELECT throws_ok(
  $$ INSERT INTO robotelos_engine_waits (wait_id, account_id, conversation_id, run_id, kind, request, payload, asked, expires_at, node_key, fingerprint)
     VALUES ('w2', 'a', 'c', 'r1', 'APPROVAL', 'Another', '{}', 1, now() + interval '30 minutes', 'await:ride', 'sha256:bb') $$,
  '23505', NULL, 'a second open approval of the same node of the same run is refused'
);
SELECT lives_ok(
  $$ INSERT INTO robotelos_engine_waits (wait_id, account_id, conversation_id, run_id, kind, request, payload, asked, expires_at, node_key, fingerprint)
     VALUES ('w2b', 'a', 'c', 'r2', 'APPROVAL', 'Another goal', '{}', 1, now() + interval '30 minutes', 'await:ride', 'sha256:cc') $$,
  'another goal of the same conversation keeps its own open approval, also for a node of the same name'
);
SELECT lives_ok(
  $$ INSERT INTO robotelos_engine_waits (wait_id, account_id, conversation_id, run_id, kind, request, payload, asked, expires_at)
     VALUES ('w3', 'a', 'c', 'r1', 'INPUT', 'A question', '{}', 1, now() + interval '30 minutes') $$,
  'a question and an approval can be open together: they are different things'
);
SELECT lives_ok(
  $$ UPDATE robotelos_engine_waits SET status = 'SUPERSEDED' WHERE wait_id = 'w1' $$,
  'an approval can be superseded'
);
SELECT lives_ok(
  $$ INSERT INTO robotelos_engine_waits (wait_id, account_id, conversation_id, run_id, kind, request, payload, asked, expires_at, node_key, fingerprint)
     VALUES ('w4', 'a', 'c', 'r1', 'APPROVAL', 'Next', '{}', 1, now() + interval '30 minutes', 'await:next', 'sha256:cc') $$,
  'once the first is closed, the next approval can be opened'
);

SELECT lives_ok(
  $$ INSERT INTO robotelos_engine_commands (command_id, account_id, conversation_id, run_id, kind, subject)
     VALUES ('cmd1', 'a', 'c', 'r1', 'APPROVE', 'w4') $$,
  'the person can approve'
);
SELECT lives_ok(
  $$ INSERT INTO robotelos_engine_commands (command_id, account_id, conversation_id, run_id, kind, subject)
     VALUES ('cmd2', 'a', 'c', 'r1', 'REJECT', 'w4') $$,
  'the person can reject'
);
SELECT throws_ok(
  $$ INSERT INTO robotelos_engine_commands (command_id, account_id, conversation_id, run_id, kind) VALUES ('cmd3', 'a', 'c', 'r1', 'PAUSE') $$,
  '23514', NULL, 'a kind of command that does not exist is still refused'
);
SELECT throws_ok(
  $$ INSERT INTO robotelos_engine_waits (wait_id, account_id, conversation_id, run_id, kind, request, payload, asked, expires_at)
     VALUES ('w5', 'a', 'c9', 'r1', 'NO_SUCH_KIND', 'x', '{}', 1, now()) $$,
  '23514', NULL, 'a kind of wait that does not exist yet is still refused'
);

SELECT * FROM finish();

ROLLBACK;
