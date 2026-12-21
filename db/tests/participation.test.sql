-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- pgTAP: the store for the assistant's participation in a call (issue #533, slice P1a; design:
-- docs/architecture/design-durable-participation.md).
--
-- What these tests pin down:
--   * the two roles, their rights, and what every other role may not do,
--   * one account cannot see, change or block the call of another account,
--   * every rule of the two guard triggers and every CHECK, each with an allowed and a refused case. A refused case names the
--     exact error, so that it cannot pass for another reason,
--   * four traces from start to end: join and leave, take-over during a create, a restored database, dismissal during a create,
--   * only the owner that reserved an activation can bring it in; after a takeover it can only be removed,
--   * one UPDATE that switches the account between two rows does not get past the guards,
--   * three traces that must not come to their end: a repeated create, a take-over that ends too early, a call without an owner.
--
-- The guards compare with the clock of the database, and the file is one long transaction. So every lease, deadline and settle
-- time starts from clock_timestamp(), and the tests wait until a settle time has passed (t_settled), not for a fixed time.
-- Two sessions at once are not tested here: that comes with the store in Go (slice P1b).

-- The isolation level has to be chosen before the first query, so these attempts run in transactions of their own. They leave
-- nothing behind but the message of the error.
BEGIN ISOLATION LEVEL REPEATABLE READ;
DO $$
BEGIN
    BEGIN
        INSERT INTO robotelos_participation_calls (account_id, call_id, generation, store_epoch)
        VALUES ('a', 'call-0000000000-isolation', 1, (SELECT epoch FROM robotelos_participation_store));
        RAISE EXCEPTION 'accepted';
    EXCEPTION WHEN OTHERS THEN
        PERFORM set_config('robotelos_test.call', SQLERRM, false);
    END;
    BEGIN
        INSERT INTO robotelos_participations (account_id, call_id, generation, activation_id, request_digest, principal, agent_id,
                                              audience, grant_id, consent_revision, permission_until, provider, resource_id, owner_epoch)
        VALUES ('a', 'call-0000000000-isolation', 1, 'one', 'd', 'p', 'a', 'both', 'g', 1, now(), 'asterisk', 'rbt-isolation', 1);
        RAISE EXCEPTION 'accepted';
    EXCEPTION WHEN OTHERS THEN
        PERFORM set_config('robotelos_test.activation', SQLERRM, false);
    END;
END
$$;
COMMIT;
BEGIN ISOLATION LEVEL SERIALIZABLE;
DO $$
BEGIN
    INSERT INTO robotelos_participation_calls (account_id, call_id, generation, store_epoch)
    VALUES ('a', 'call-0000000000-isolation', 1, (SELECT epoch FROM robotelos_participation_store));
    RAISE EXCEPTION 'accepted';
EXCEPTION WHEN OTHERS THEN
    PERFORM set_config('robotelos_test.serializable', SQLERRM, false);
END
$$;
COMMIT;

BEGIN;

SELECT plan(465);

-- pgTAP keeps its results in temporary tables owned by the session user. The role switches below need access to them.
DO $$
DECLARE
    r record;
BEGIN
    FOR r IN SELECT c.relname, c.relkind FROM pg_class c
              WHERE c.relnamespace = pg_my_temp_schema() AND c.relkind IN ('r', 'S')
    LOOP
        EXECUTE format('GRANT ALL ON %s %I TO robotelos_participation, robotelos_participation_sweeper, robotelos_participation_operator',
                       CASE r.relkind WHEN 'S' THEN 'SEQUENCE' ELSE 'TABLE' END, r.relname);
    END LOOP;
END
$$;

-- Helpers -----------------------------------------------------------------------------------------------------------
-- They run with the rights of the caller. A call is named by a short word; its ID is 'call-0000000000-<word>'. An update
-- that reaches no row raises an error, so that "allowed" never means "nothing happened".

CREATE FUNCTION t_call(name text, generation bigint DEFAULT 1) RETURNS void LANGUAGE sql AS $$
    INSERT INTO robotelos_participation_calls (account_id, call_id, generation, owner, epoch, lease_until, store_epoch)
    VALUES (current_setting('robotelos.account_id'), 'call-0000000000-' || name, generation, 'owner-1', 1,
            clock_timestamp() + interval '10 minutes',
            (SELECT epoch FROM robotelos_participation_store));
$$;

-- The epoch of a call that the caller can see. A new activation carries it as its owner epoch.
CREATE FUNCTION t_epoch(name text, generation bigint DEFAULT 1) RETURNS bigint LANGUAGE sql AS $$
    SELECT c.epoch FROM robotelos_participation_calls c
     WHERE c.account_id = current_setting('robotelos.account_id') AND c.call_id = 'call-0000000000-' || name AND c.generation = t_epoch.generation;
$$;

CREATE FUNCTION t_join(name text, activation text DEFAULT 'one', generation bigint DEFAULT 1) RETURNS void LANGUAGE sql AS $$
    INSERT INTO robotelos_participations (account_id, call_id, generation, activation_id, request_digest, principal, agent_id, audience,
                                          grant_id, consent_revision, permission_until, provider, resource_id, owner_epoch)
    VALUES (current_setting('robotelos.account_id'), 'call-0000000000-' || name, generation, activation, 'digest', 'person', 'agent', 'both',
            'grant', 1, clock_timestamp() + interval '10 seconds', 'asterisk',
            'rbt-' || current_setting('robotelos.account_id') || '-' || name || '-' || generation || '-' || activation,
            t_epoch(name, generation));
$$;

CREATE FUNCTION t_open(name text) RETURNS void LANGUAGE sql AS $$
    SELECT t_call(name);
    SELECT t_join(name);
$$;

CREATE FUNCTION t_set(name text, change text, activation text DEFAULT 'one') RETURNS void LANGUAGE plpgsql AS $$
DECLARE
    n bigint;
BEGIN
    EXECUTE format('UPDATE robotelos_participations SET %s WHERE call_id = %L AND activation_id = %L',
                   change, 'call-0000000000-' || name, activation);
    GET DIAGNOSTICS n = ROW_COUNT;
    IF n <> 1 THEN
        RAISE EXCEPTION 'the update of activation % reached % rows', name, n;
    END IF;
END
$$;

CREATE FUNCTION t_set_call(name text, change text, generation bigint DEFAULT 1) RETURNS void LANGUAGE plpgsql AS $$
DECLARE
    n bigint;
BEGIN
    EXECUTE format('UPDATE robotelos_participation_calls SET %s WHERE call_id = %L AND generation = %s',
                   change, 'call-0000000000-' || name, generation);
    GET DIAGNOSTICS n = ROW_COUNT;
    IF n <> 1 THEN
        RAISE EXCEPTION 'the update of call % reached % rows', name, n;
    END IF;
END
$$;

-- Changes the calls (or the activations) <name>1 and <name>2 in one UPDATE, and sets the account to <account> before the guard looks
-- at the second row. Row level security read the account at the start of the UPDATE and does not read it again.
CREATE FUNCTION t_pair(tab text, name text, change text, account text) RETURNS void LANGUAGE plpgsql AS $$
DECLARE
    n bigint;
BEGIN
    EXECUTE format('UPDATE %I SET %s, %s CASE call_id WHEN %L THEN set_config(''robotelos.account_id'', %L, true) ELSE '''' END) '
                   'WHERE call_id IN (%L, %L)',
                   tab, change, CASE tab WHEN 'robotelos_participation_calls' THEN 'event_cursor = (' ELSE 'checks = length(' END,
                   'call-0000000000-' || name || '2', account, 'call-0000000000-' || name || '1', 'call-0000000000-' || name || '2');
    GET DIAGNOSTICS n = ROW_COUNT;
    IF n <> 2 THEN
        RAISE EXCEPTION 'the update of % reached % rows', name, n;
    END IF;
END
$$;

-- The owner renews its lease and the permission.
CREATE FUNCTION t_renew(name text) RETURNS void LANGUAGE sql AS $$
    SELECT t_set_call(name, 'lease_until = lease_until + interval ''2 seconds''');
    SELECT t_set(name, 'permission_until = permission_until + interval ''2 seconds''');
$$;

-- The lease of the owner ends now, as if the owner had stopped some time ago.
CREATE FUNCTION t_lapse(name text) RETURNS void LANGUAGE sql AS $$
    SELECT t_set_call(name, 'lease_until = clock_timestamp()');
$$;

-- Another owner takes the call over.
CREATE FUNCTION t_take(name text, who text, number bigint) RETURNS void LANGUAGE sql AS $$
    SELECT t_set_call(name, format('owner = %L, epoch = %s, lease_until = clock_timestamp() + interval ''10 minutes''', who, number));
$$;

-- Writes the intent of a create or attach with the epoch of the call. settle: when the result counts, as a distance from now.
-- The deadline is in the middle of it.
CREATE FUNCTION t_begin(name text, command text, settle interval DEFAULT '2 seconds') RETURNS void LANGUAGE sql AS $$
    SELECT t_set(name, format('operation = %L, observed = ''unknown'', operation_deadline = clock_timestamp() + %L::interval / 2, '
                              'settle_after = greatest(settle_after, clock_timestamp() + %L::interval), '
                              'operation_epoch = (SELECT c.epoch FROM robotelos_participation_calls c '
                              'WHERE c.account_id = robotelos_participations.account_id AND c.call_id = robotelos_participations.call_id '
                              'AND c.generation = robotelos_participations.generation)',
                              command, settle, settle));
$$;

-- Waits until the settle time of an activation has passed.
CREATE FUNCTION t_settled(name text, activation text DEFAULT 'one') RETURNS void LANGUAGE plpgsql AS $$
DECLARE
    until timestamptz;
BEGIN
    SELECT settle_after INTO STRICT until FROM robotelos_participations WHERE call_id = 'call-0000000000-' || name AND activation_id = activation;
    WHILE clock_timestamp() <= until LOOP
        PERFORM pg_sleep(extract(epoch FROM until - clock_timestamp()) + 0.01);
    END LOOP;
END
$$;

-- The result of the command that is on its way.
CREATE FUNCTION t_finish(name text, observed text) RETURNS void LANGUAGE sql AS $$
    SELECT t_set(name, format('operation = '''', operation_deadline = NULL, observed = %L', observed));
$$;

-- Moves an activation to another state, with what "ended" needs beside it.
CREATE FUNCTION t_to(name text, target text) RETURNS void LANGUAGE sql AS $$
    SELECT t_set(name, CASE target WHEN 'ended' THEN 'state = ''ended'', wanted = ''absent'', ended_at = now()'
                                   ELSE format('state = %L', target) END);
$$;

-- An assistant that is in the call and may hear and speak.
CREATE FUNCTION t_active(name text) RETURNS void LANGUAGE sql AS $$
    SELECT t_open(name);
    SELECT t_begin(name, 'create');
    SELECT t_finish(name, 'present');
    SELECT t_begin(name, 'attach');
    SELECT t_finish(name, 'present');
    SELECT t_to(name, 'active');
$$;

-- The rows of these three functions are refused, or allowed, for the one value that the test names.
CREATE FUNCTION t_call_id(id text) RETURNS void LANGUAGE sql AS $$
    INSERT INTO robotelos_participation_calls (account_id, call_id, generation, store_epoch)
    VALUES ('a', id, 1, (SELECT epoch FROM robotelos_participation_store));
$$;

CREATE FUNCTION t_first(name text, epoch bigint, store uuid, owner text DEFAULT 'owner-1', lease interval DEFAULT '6 seconds')
RETURNS void LANGUAGE sql AS $$
    INSERT INTO robotelos_participation_calls (account_id, call_id, generation, epoch, store_epoch, owner, lease_until)
    VALUES ('a', 'call-0000000000-' || name, 1, epoch, store, owner, CASE WHEN owner <> '' THEN clock_timestamp() + lease END);
$$;

CREATE FUNCTION t_start(name text, change jsonb, account text DEFAULT 'a') RETURNS void LANGUAGE sql AS $$
    INSERT INTO robotelos_participations (account_id, call_id, generation, activation_id, request_digest, principal, agent_id, audience,
                                          grant_id, consent_revision, permission_until, provider, resource_id,
                                          state, wanted, observed, operation, operation_deadline, settle_after, next_check, ended_at,
                                          owner_epoch)
    SELECT account, 'call-0000000000-' || name, 1, r->>'activation_id', r->>'request_digest', r->>'principal', r->>'agent_id', r->>'audience',
           r->>'grant_id', 1, coalesce((r->>'permission_until')::timestamptz, now()), r->>'provider', r->>'resource_id', r->>'state', r->>'wanted', r->>'observed', r->>'operation',
           CASE WHEN r->>'operation' <> '' THEN now() END, coalesce((r->>'settle_after')::timestamptz, now()),
           (r->>'next_check')::timestamptz, (r->>'ended_at')::timestamptz,
           CASE WHEN r ? 'owner_epoch' THEN (r->>'owner_epoch')::bigint ELSE t_epoch(name) END
      FROM (SELECT '{"activation_id": "start", "request_digest": "d", "principal": "p", "agent_id": "a", "audience": "both", "grant_id": "g",
                     "provider": "asterisk", "resource_id": "rbt-start", "state": "reserved", "wanted": "present", "observed": "none",
                     "operation": ""}'::jsonb || change AS r) v;
$$;

-- The message of a CHECK constraint.
CREATE FUNCTION t_check(tab text, con text) RETURNS text LANGUAGE sql IMMUTABLE AS $$
    SELECT format('new row for relation "%s" violates check constraint "%s"', tab, con);
$$;

-- Writes the record that writes an activation off. The login and the time are the defaults of the table.
CREATE FUNCTION t_record(name text, who text DEFAULT 'Jane Operator', why text DEFAULT 'the media server is gone for good',
                         account text DEFAULT 'a', activation text DEFAULT 'one') RETURNS void LANGUAGE sql AS $$
    INSERT INTO robotelos_participation_write_offs (account_id, call_id, generation, activation_id, operator_name, reason)
    VALUES (account, 'call-0000000000-' || name, 1, activation, who, why);
$$;

-- The roles ---------------------------------------------------------------------------------------------------------

SELECT has_role('robotelos_participation');
SELECT has_role('robotelos_participation_sweeper');
SELECT is_empty(
  $$ SELECT rolname FROM pg_roles WHERE rolname IN ('robotelos_participation', 'robotelos_participation_sweeper')
        AND (rolcanlogin OR rolsuper OR rolbypassrls OR rolcreaterole OR rolcreatedb OR rolreplication) $$,
  'neither role can log in, is a superuser, bypasses row level security or manages roles or databases');
SELECT is_empty(
  $$ SELECT 1 FROM pg_auth_members m JOIN pg_roles r ON r.oid = m.member
      WHERE r.rolname IN ('robotelos_participation', 'robotelos_participation_sweeper') $$,
  'neither role is a member of another role');
SELECT ok(has_schema_privilege('robotelos_participation', current_schema(), 'USAGE'), 'the participation role uses the schema');
SELECT ok(has_schema_privilege('robotelos_participation_sweeper', current_schema(), 'USAGE'), 'the sweeper uses the schema');

-- The tables --------------------------------------------------------------------------------------------------------

SELECT columns_are('robotelos_participation_store', ARRAY['singleton', 'epoch', 'rotated_at']);
SELECT columns_are('robotelos_participation_calls', ARRAY['account_id', 'call_id', 'generation', 'owner', 'epoch', 'lease_until',
  'store_epoch', 'authority_revision', 'event_cursor', 'created_at', 'updated_at']);
SELECT columns_are('robotelos_participations', ARRAY['account_id', 'call_id', 'generation', 'activation_id', 'owner_epoch', 'request_digest', 'principal',
  'agent_id', 'audience', 'grant_id', 'consent_revision', 'permission_until', 'provider', 'resource_id', 'state', 'wanted', 'observed',
  'operation', 'operation_epoch', 'operation_deadline', 'settle_after', 'next_check', 'checks', 'created_at', 'updated_at', 'ended_at', 'closing_at']);
SELECT col_is_pk('robotelos_participation_calls', ARRAY['account_id', 'call_id', 'generation']);
SELECT col_is_pk('robotelos_participations', ARRAY['account_id', 'call_id', 'generation', 'activation_id']);
SELECT fk_ok('robotelos_participations', ARRAY['account_id', 'call_id', 'generation'],
             'robotelos_participation_calls', ARRAY['account_id', 'call_id', 'generation']);
SELECT is((SELECT confdeltype::text FROM pg_constraint WHERE conrelid = 'robotelos_participations'::regclass AND contype = 'f'), 'a',
  'a deleted call does not take its activations with it');
SELECT set_eq(
  $$ SELECT c.relname || '.' || a.attname FROM pg_attribute a JOIN pg_class c ON c.oid = a.attrelid
      WHERE a.attrelid IN ('robotelos_participation_store'::regclass, 'robotelos_participation_calls'::regclass,
                           'robotelos_participations'::regclass)
        AND a.attnum > 0 AND NOT a.attisdropped AND NOT a.attnotnull $$,
  ARRAY['robotelos_participation_calls.lease_until', 'robotelos_participations.operation_deadline', 'robotelos_participations.settle_after',
        'robotelos_participations.next_check', 'robotelos_participations.ended_at', 'robotelos_participations.closing_at'],
  'only these columns may be empty');
SELECT has_index('robotelos_participation_calls', 'robotelos_participation_calls_lease_idx', ARRAY['lease_until']);
SELECT has_index('robotelos_participations', 'robotelos_participations_next_check_idx', ARRAY['next_check']);

SELECT is((SELECT count(*) FROM robotelos_participation_store), 1::bigint, 'the store epoch is one row');
SELECT throws_ok($$ INSERT INTO robotelos_participation_store DEFAULT VALUES $$, '23505', NULL, 'no second row');
SELECT throws_ok($$ INSERT INTO robotelos_participation_store (singleton) VALUES (false) $$, '23514',
  t_check('robotelos_participation_store', 'robotelos_participation_store_singleton_check'), 'no second row under another key');

-- Row level security and rights --------------------------------------------------------------------------------------

SELECT is_empty(
  $$ SELECT relname FROM pg_class WHERE oid IN ('robotelos_participation_calls'::regclass, 'robotelos_participations'::regclass)
        AND NOT (relrowsecurity AND relforcerowsecurity) $$,
  'row level security is enabled and forced on both tables');
SELECT policies_are('robotelos_participation_calls', ARRAY['account_isolation', 'participation_sweep', 'operator_read']);
SELECT policies_are('robotelos_participations', ARRAY['account_isolation', 'participation_sweep', 'written_off_by_operator', 'operator_read', 'operator_write_off']);
SELECT policy_roles_are('robotelos_participation_calls', 'account_isolation', ARRAY['robotelos_participation']);
SELECT policy_roles_are('robotelos_participations', 'account_isolation', ARRAY['robotelos_participation']);
SELECT policy_roles_are('robotelos_participations', 'written_off_by_operator', ARRAY['robotelos_participation']);
SELECT policy_roles_are('robotelos_participation_calls', 'participation_sweep', ARRAY['robotelos_participation_sweeper']);
SELECT policy_roles_are('robotelos_participations', 'participation_sweep', ARRAY['robotelos_participation_sweeper']);
SELECT policy_cmd_is('robotelos_participation_calls', 'participation_sweep', 'SELECT');
SELECT policy_cmd_is('robotelos_participations', 'participation_sweep', 'SELECT');

SELECT table_privs_are('robotelos_participation_store', 'robotelos_participation', ARRAY['SELECT']);
SELECT table_privs_are('robotelos_participation_calls', 'robotelos_participation', ARRAY['SELECT', 'INSERT']);
SELECT table_privs_are('robotelos_participations', 'robotelos_participation', ARRAY['SELECT', 'INSERT']);
SELECT table_privs_are('robotelos_participation_store', 'robotelos_participation_sweeper', ARRAY['SELECT']);
SELECT table_privs_are('robotelos_participation_calls', 'robotelos_participation_sweeper', ARRAY[]::text[]);
SELECT table_privs_are('robotelos_participations', 'robotelos_participation_sweeper', ARRAY[]::text[]);

CREATE FUNCTION t_columns(who text, tab text, priv text) RETURNS SETOF text LANGUAGE sql AS $$
    SELECT a.attname::text FROM pg_attribute a
     WHERE a.attrelid = tab::regclass AND a.attnum > 0 AND NOT a.attisdropped AND has_column_privilege(who, tab, a.attname::text, priv);
$$;
SELECT set_eq($$ SELECT t_columns('robotelos_participation', 'robotelos_participation_calls', 'UPDATE') $$,
  ARRAY['owner', 'epoch', 'lease_until', 'store_epoch', 'authority_revision', 'event_cursor', 'updated_at'],
  'the columns of a call that may change');
SELECT set_eq($$ SELECT t_columns('robotelos_participation', 'robotelos_participations', 'UPDATE') $$,
  ARRAY['permission_until', 'state', 'wanted', 'observed', 'operation', 'operation_epoch', 'operation_deadline', 'settle_after', 'next_check',
        'checks', 'updated_at', 'ended_at'],
  'the columns of an activation that may change: not identity, owner epoch, digest, grant or resource name');
SELECT set_eq($$ SELECT t_columns('robotelos_participation_sweeper', 'robotelos_participation_calls', 'SELECT') $$,
  ARRAY['account_id', 'call_id', 'generation', 'owner', 'epoch', 'lease_until', 'store_epoch'], 'what the sweeper reads of a call');
SELECT set_eq($$ SELECT t_columns('robotelos_participation_sweeper', 'robotelos_participations', 'SELECT') $$,
  ARRAY['account_id', 'call_id', 'generation', 'provider', 'resource_id', 'state', 'settle_after', 'next_check', 'created_at', 'closing_at'],
  'what the sweeper reads of an activation: no owner epoch, principal, agent, audience or grant');
SELECT is_empty(
  $$ SELECT p, t FROM unnest(ARRAY['INSERT', 'UPDATE']) p, unnest(ARRAY['robotelos_participation_calls', 'robotelos_participations']) t
      WHERE has_any_column_privilege('robotelos_participation_sweeper', t, p) $$,
  'the sweeper writes no column');

SELECT is_empty(
  $$ SELECT w.rolname, c.relname FROM pg_class c, pg_roles w
      WHERE w.rolname IN ('robotelos_participation', 'robotelos_participation_sweeper')
        AND c.relnamespace = current_schema()::regnamespace AND c.relkind IN ('r', 'p', 'v', 'm', 'f')
        AND c.relname NOT IN ('robotelos_participation_store', 'robotelos_participation_calls', 'robotelos_participations',
                              'robotelos_schema_migrations')
        AND (has_table_privilege(w.oid, c.oid, 'SELECT, INSERT, UPDATE, DELETE, TRUNCATE, REFERENCES, TRIGGER')
             OR has_any_column_privilege(w.oid, c.oid, 'SELECT, INSERT, UPDATE, REFERENCES')) $$,
  'neither role has a right on another table: no conversation, goal or operation');
SELECT cmp_ok((SELECT count(*) FROM pg_class c WHERE c.relnamespace = current_schema()::regnamespace AND c.relkind IN ('r', 'p')),
  '>', 20::bigint, 'the test before this one looked at the other tables');
SELECT is_empty(
  $$ SELECT w.rolname, t FROM pg_roles w,
            unnest(ARRAY['robotelos_participation_store', 'robotelos_participation_calls', 'robotelos_participations']) t
      WHERE w.rolname LIKE 'robotelos\_%' AND NOT w.rolsuper
        AND w.rolname NOT IN ('robotelos_participation', 'robotelos_participation_sweeper', 'robotelos_participation_operator')
        AND (has_table_privilege(w.oid, t, 'SELECT, INSERT, UPDATE, DELETE, TRUNCATE, REFERENCES, TRIGGER')
             OR has_any_column_privilege(w.oid, t, 'SELECT, INSERT, UPDATE, REFERENCES')) $$,
  'no other role has a right on the new tables');
SELECT is((SELECT count(*) FROM pg_roles WHERE rolname IN ('robotelos_app', 'robotelos_worker', 'robotelos_engine', 'robotelos_retention')),
  4::bigint, 'the test before this one looked at the existing roles');

-- Accounts ----------------------------------------------------------------------------------------------------------

SET LOCAL ROLE robotelos_participation;

SELECT set_config('robotelos.account_id', 'b', true);
SELECT t_open('shared');
SELECT set_config('robotelos.account_id', 'a', true);

-- Two accounts in one call: each has its own owner and its own activation.
SELECT is_empty($$ SELECT 1 FROM robotelos_participation_calls $$, 'an account does not see the call of another account');
SELECT is_empty($$ SELECT 1 FROM robotelos_participations $$, 'an account does not see the activation of another account');
SELECT lives_ok($$ SELECT t_open('shared') $$, 'an open activation of one account does not block another account in the same call');
SELECT results_eq($$ SELECT account_id FROM robotelos_participations $$, $$ VALUES ('a') $$, 'an account sees only its own activation');
SELECT results_eq($$ SELECT account_id FROM robotelos_participation_calls $$, $$ VALUES ('a') $$, 'an account sees only its own call');

SELECT throws_ok(
  $$ INSERT INTO robotelos_participation_calls (account_id, call_id, generation, store_epoch)
     VALUES ('b', 'call-0000000000-foreign', 1, (SELECT epoch FROM robotelos_participation_store)) $$,
  '42501', 'new row violates row-level security policy for table "robotelos_participation_calls"', 'no call for another account');
UPDATE robotelos_participation_calls SET owner = 'thief', epoch = 9 WHERE account_id = 'b';
UPDATE robotelos_participations SET wanted = 'absent' WHERE account_id = 'b';

SELECT throws_ok($$ DELETE FROM robotelos_participation_calls $$, '42501',
  'permission denied for table robotelos_participation_calls', 'no call is deleted');
SELECT throws_ok($$ DELETE FROM robotelos_participations $$, '42501',
  'permission denied for table robotelos_participations', 'no activation is deleted');
SELECT throws_ok(format('SELECT t_set(''shared'', %L)', col || ' = ''rbt-other'''), '42501',
  'permission denied for table robotelos_participations', col || ' is fixed')
  FROM unnest(ARRAY['activation_id', 'request_digest', 'principal', 'grant_id', 'resource_id']) col;
SELECT throws_ok($$ SELECT t_set_call('shared', 'call_id = ''call-0000000000-other''') $$, '42501',
  'permission denied for table robotelos_participation_calls', 'the call ID is fixed');
SELECT throws_ok($$ UPDATE robotelos_participation_store SET epoch = gen_random_uuid() $$, '42501',
  'permission denied for table robotelos_participation_store', 'the store epoch is not for the controller');

SELECT set_config('robotelos.account_id', '', true);
SELECT is_empty($$ SELECT 1 FROM robotelos_participation_calls $$, 'without an account no call is visible');
SELECT is_empty($$ SELECT 1 FROM robotelos_participations $$, 'without an account no activation is visible');

SELECT set_config('robotelos.account_id', 'b', true);
SELECT results_eq($$ SELECT owner, epoch FROM robotelos_participation_calls $$, $$ VALUES ('owner-1', 1::bigint) $$,
  'the call of the other account is unchanged');
SELECT results_eq($$ SELECT wanted FROM robotelos_participations $$, $$ VALUES ('present') $$, 'the activation of the other account is unchanged');

-- Three rules that the guard would refuse first, so they are shown without it: the account of a new activation, the words of
-- the state, and that a state is never empty.
RESET ROLE;
ALTER TABLE robotelos_participations DISABLE TRIGGER robotelos_participations_guard;
SET LOCAL ROLE robotelos_participation;
SELECT set_config('robotelos.account_id', 'a', true);
SELECT throws_ok($$ SELECT t_start('shared', '{}', 'b') $$, '42501',
  'new row violates row-level security policy for table "robotelos_participations"', 'no activation for another account');
SELECT throws_ok($$ SELECT t_to('shared', 'failed') $$, '23514', t_check('robotelos_participations', 'robotelos_participations_state_check'),
  'there is no state "failed"');
RESET ROLE;
SELECT throws_ok($$ SELECT t_set('shared', 'state = NULL') $$, '23502',
  'null value in column "state" of relation "robotelos_participations" violates not-null constraint', 'the column for the state is never empty');
ALTER TABLE robotelos_participations ENABLE TRIGGER robotelos_participations_guard;
SET LOCAL ROLE robotelos_participation;

SELECT throws_ok($$ SELECT t_set('shared', 'state = NULL') $$, '23514', 'an activation does not go from reserved to <NULL>',
  'the guard refuses an empty state too');
SELECT throws_ok($$ SELECT t_set('shared', 'wanted = ''maybe''') $$, '23514',
  t_check('robotelos_participations', 'robotelos_participations_wanted_check'), 'wanted has two words');
SELECT throws_ok($$ SELECT t_set('shared', 'observed = ''maybe''') $$, '23514',
  t_check('robotelos_participations', 'robotelos_participations_observed_check'), 'observed has four words');
SELECT throws_ok($$ SELECT t_set('shared', 'operation = ''mute'', operation_deadline = now()') $$, '23514',
  t_check('robotelos_participations', 'robotelos_participations_operation_check'), 'an operation is create, attach or remove');

-- A call: what its columns accept -----------------------------------------------------------------------------------

SELECT lives_ok($$ SELECT t_call_id('Abc_-0123456789z') $$, 'our own opaque ID of 16 characters');
SELECT lives_ok($$ SELECT t_call_id(repeat('x', 128)) $$, 'our own opaque ID of 128 characters');
SELECT throws_ok(format('SELECT t_call_id(%L)', id), '23514',
  t_check('robotelos_participation_calls', 'robotelos_participation_calls_call_id_check'), why)
  FROM (VALUES ('+491234567890123456', 'no phone number'), ('491234567890123456', 'no phone number without the plus'),
               ('a84b4c76e66710@host.example', 'no SIP Call-ID'), ('abc_-0123456789', 'no short ID'),
               (repeat('x', 129), 'no long ID')) v(id, why);
SELECT throws_ok($$ SELECT t_call('zero', 0) $$, '23514',
  t_check('robotelos_participation_calls', 'robotelos_participation_calls_generation_check'), 'a generation starts at 1');

SELECT set_config('robotelos.account_id', repeat('x', 256), true);
SELECT throws_ok($$ SELECT t_call('account') $$, '23514',
  t_check('robotelos_participation_calls', 'robotelos_participation_calls_account_id_check'), 'the account is bounded');
SELECT set_config('robotelos.account_id', 'a', true);

SELECT t_call('call');
SELECT throws_ok($$ SELECT t_set_call('call', 'lease_until = NULL') $$, '23514',
  t_check('robotelos_participation_calls', 'robotelos_participation_calls_owner_lease'), 'an owner has a lease');
SELECT throws_ok($$ SELECT t_set_call('call', 'owner = ''''') $$, '23514',
  t_check('robotelos_participation_calls', 'robotelos_participation_calls_owner_lease'), 'no lease without an owner');
SELECT throws_ok($$ SELECT t_lapse('call'); SELECT t_set_call('call', 'owner = repeat(''x'', 129), epoch = 2') $$, '23514',
  t_check('robotelos_participation_calls', 'robotelos_participation_calls_owner_check'), 'the name of an owner is bounded');
SELECT throws_ok($$ SELECT t_set_call('call', 'event_cursor = repeat(''x'', 1025)') $$, '23514',
  t_check('robotelos_participation_calls', 'robotelos_participation_calls_event_cursor_check'), 'the event cursor is bounded');

-- A call: how it starts and what changes ----------------------------------------------------------------------------

SELECT lives_ok($$ SELECT t_first('epoch0', 0, (SELECT epoch FROM robotelos_participation_store), '') $$, 'a call starts with epoch 0 and no owner');
SELECT lives_ok($$ SELECT t_first('epoch1', 1, (SELECT epoch FROM robotelos_participation_store)) $$, 'a call starts with epoch 1 and an owner');
SELECT throws_ok($$ SELECT t_first('ownerless', 1, (SELECT epoch FROM robotelos_participation_store), '') $$, '23514',
  'a new call has an owner exactly when its epoch is 1', 'a call does not start with epoch 1 and no owner');
SELECT throws_ok($$ SELECT t_first('zero', 0, (SELECT epoch FROM robotelos_participation_store)) $$, '23514',
  'a new call has an owner exactly when its epoch is 1', 'a call does not start with epoch 0 and an owner');
SELECT throws_ok($$ SELECT t_first('epoch2', 2, (SELECT epoch FROM robotelos_participation_store)) $$, '23514',
  'a new call starts with epoch 0 or 1', 'a call does not start with epoch 2');
SELECT throws_ok($$ SELECT t_first('old', 1, gen_random_uuid()) $$, '23514',
  'a new call needs the current store epoch', 'a call does not start with another store epoch');

SELECT lives_ok($$ SELECT t_set_call('call', 'lease_until = lease_until + interval ''2 seconds''') $$, 'the owner renews its lease');
SELECT throws_ok($$ SELECT t_take('call', 'owner-2', 2) $$, '23514',
  'a call gets another owner only after the lease of the old one has ended', 'no new owner while the lease runs');
SELECT t_lapse('call');
SELECT lives_ok($$ SELECT t_take('call', 'owner-2', 2) $$, 'a new owner with a higher epoch, after the lease has ended');
SELECT lives_ok($$ SELECT t_set_call('epoch0', 'owner = ''owner-1'', epoch = 1, lease_until = clock_timestamp() + interval ''6 seconds''') $$,
  'a call without an owner gets one at once');
SELECT throws_ok($$ SELECT t_set_call('call', 'epoch = 4') $$, '23514', 'the epoch of a call grows by one', 'the epoch does not jump');
SELECT lives_ok($$ SELECT t_set_call('call', 'epoch = 3') $$, 'the epoch grows by one while the owner stays');
SELECT throws_ok($$ SELECT t_set_call('call', 'owner = ''owner-3''') $$, '23514',
  'a new owner of a call needs a higher epoch', 'no new owner with the same epoch');
SELECT throws_ok($$ SELECT t_set_call('call', 'epoch = 2') $$, '23514', 'the epoch of a call never falls', 'the epoch does not fall');
SELECT lives_ok($$ SELECT t_set_call('call', 'authority_revision = 5') $$, 'the authority revision grows');
SELECT throws_ok($$ SELECT t_set_call('call', 'authority_revision = 4') $$, '23514',
  'the authority revision of a call never falls', 'the authority revision does not fall');

-- The owner's lease is not the permission lease.
SELECT t_open('leases');
CREATE TEMPORARY TABLE before_renewal AS SELECT permission_until FROM robotelos_participations WHERE call_id = 'call-0000000000-leases';
SELECT t_set_call('leases', 'lease_until = lease_until + interval ''2 seconds''');
SELECT results_eq($$ SELECT permission_until FROM robotelos_participations WHERE call_id = 'call-0000000000-leases' $$,
  $$ SELECT permission_until FROM before_renewal $$, 'renewing the lease of the owner does not change the permission');

-- Giving a call back.
SELECT t_open('back');
SELECT throws_ok($$ SELECT t_set_call('back', 'owner = '''', lease_until = NULL') $$, '23514',
  'a call keeps its owner while an activation is open', 'the owner stays while an activation is reserved');
SELECT t_to('back', 'closing');
SELECT throws_ok($$ SELECT t_set_call('back', 'owner = '''', lease_until = NULL') $$, '23514',
  'a call keeps its owner while an activation is open', 'the owner stays while an activation is closing');
SELECT t_active('busy');
SELECT throws_ok($$ SELECT t_set_call('busy', 'owner = '''', lease_until = NULL') $$, '23514',
  'a call keeps its owner while an activation is open', 'the owner stays while an activation is active');
SELECT t_to('back', 'ended');
SELECT lives_ok($$ SELECT t_set_call('back', 'owner = '''', lease_until = NULL') $$, 'the owner gives the call back when every activation has ended');
SELECT results_eq($$ SELECT epoch FROM robotelos_participation_calls WHERE call_id = 'call-0000000000-back' $$, $$ VALUES (1::bigint) $$,
  'the epoch stays');

-- The account is switched inside one UPDATE: the guard does not see the second call, so it does not see its open activation either.
SELECT t_call('both1'), t_call('both2');
SELECT lives_ok($$ SELECT t_pair('robotelos_participation_calls', 'both', 'owner = '''', lease_until = NULL', 'a') $$,
  'two calls without an activation are given back in one update');
SELECT t_call('swap1');
SELECT t_open('swap2');
SELECT throws_ok($$ SELECT t_pair('robotelos_participation_calls', 'swap', 'owner = '''', lease_until = NULL', 'b') $$, '23514',
  'a call that the caller does not see keeps its owner and its store epoch', 'an account that is switched inside the update does not hide an open activation');
SELECT set_config('robotelos.account_id', 'a', true);

-- An activation: how it starts --------------------------------------------------------------------------------------

SELECT throws_ok(format('SELECT t_start(''call'', %L)', change), '23514',
  'a new activation starts as reserved and wanted, with nothing observed and no operation', 'an activation does not start ' || why)
  FROM (VALUES ('{"state": "active", "observed": "present"}', 'as active'),
               ('{"state": "ended", "wanted": "absent", "ended_at": "2026-12-16"}', 'as ended'),
               ('{"state": "written_off"}', 'as written off'), ('{"state": null}', 'without a state'), ('{"wanted": "absent"}', 'unwanted'),
               ('{"observed": "present"}', 'as present'), ('{"operation": "remove"}', 'with an operation'),
               ('{"ended_at": "2026-12-16"}', 'with an end')) v(change, why);
SELECT lives_ok($$ SELECT t_start('call', '{}') $$, 'an activation starts as reserved');

-- One assistant for each call, across generations; and a resource name is used once in all accounts.
SELECT throws_ok($$ SELECT t_join('call', 'second') $$, '23505',
  'duplicate key value violates unique constraint "robotelos_participations_one_open"', 'one open activation in a call');
SELECT t_call('call', 2);
SELECT throws_ok($$ SELECT t_join('call', 'second', 2) $$, '23505',
  'duplicate key value violates unique constraint "robotelos_participations_one_open"', 'one open activation across generations');
SELECT lives_ok($$ SELECT t_call('back', 2); SELECT t_join('back', 'second', 2) $$, 'a new activation in a new generation after the end of the first');
SELECT set_config('robotelos.account_id', 'b', true);
SELECT t_call('name');
SELECT throws_ok($$ SELECT t_start('name', '{}', 'b') $$, '23505',
  'duplicate key value violates unique constraint "robotelos_participations_resource_once"', 'a resource name is used once, also in another account');
SELECT set_config('robotelos.account_id', 'a', true);

SELECT t_call('name');
SELECT throws_ok(format('SELECT t_start(''name'', jsonb_build_object(%L, %L))', col, val), '23514',
  t_check('robotelos_participations', 'robotelos_participations_' || col || '_check'), why)
  FROM (VALUES ('resource_id', 'person-1', 'a resource name has our prefix'), ('resource_id', 'rbt-', 'a resource name is more than the prefix'),
               ('resource_id', 'rbt-' || repeat('x', 252), 'the resource name is bounded'), ('activation_id', repeat('x', 129), 'the activation ID is bounded'),
               ('request_digest', repeat('x', 129), 'the digest is bounded'), ('principal', repeat('x', 256), 'the principal is bounded'),
               ('agent_id', repeat('x', 256), 'the agent is bounded'), ('audience', repeat('x', 256), 'the audience is bounded'),
               ('grant_id', repeat('x', 256), 'the grant is bounded'), ('provider', repeat('x', 65), 'the provider is bounded')) v(col, val, why);
SELECT lives_ok($$ SELECT t_start('name', jsonb_build_object('resource_id', 'rbt-' || repeat('x', 251))) $$, 'a resource name of 255 characters');

-- An activation: the wish -------------------------------------------------------------------------------------------

SELECT t_open('wish');
SELECT lives_ok($$ SELECT t_set('wish', 'wanted = ''absent''') $$, 'present becomes absent');
SELECT throws_ok($$ SELECT t_set('wish', 'wanted = ''present''') $$, '23514', 'a wish for absence is final', 'absent does not become present');
SELECT throws_ok($$ SELECT t_begin('wish', 'create') $$, '23514',
  'a create or attach needs a reserved and wanted activation', 'no create for an unwanted activation');
SELECT throws_ok($$ SELECT t_begin('wish', 'attach') $$, '23514',
  'a create or attach needs a reserved and wanted activation', 'no attach for an unwanted activation');
SELECT throws_ok($$ SELECT t_set('wish', 'state = ''active'', observed = ''present'', settle_after = clock_timestamp()') $$, '23514',
  'only a wanted activation becomes active', 'an unwanted activation does not become active');
SELECT lives_ok($$ SELECT t_set('wish', 'operation = ''remove'', operation_deadline = now()') $$, 'a remove for an unwanted activation');

-- An activation: the states -----------------------------------------------------------------------------------------

SELECT lives_ok($$ SELECT t_active('states') $$, 'reserved becomes active');
SELECT throws_ok(format('SELECT t_to(''states'', %L)', s), '23514', 'an activation does not go from active to ' || s, 'active does not become ' || s)
  FROM unnest(ARRAY['reserved', 'ended', 'written_off']) s;
SELECT throws_ok($$ SELECT t_begin('states', 'create') $$, '23514',
  'a create or attach needs a reserved and wanted activation', 'no create for an active activation');
SELECT throws_ok($$ SELECT t_set('states', 'observed = ''unknown''') $$, '23514',
  t_check('robotelos_participations', 'robotelos_participations_active_present'), 'active needs a resource that was seen');
SELECT lives_ok($$ SELECT t_to('states', 'closing') $$, 'active becomes closing');
SELECT throws_ok(format('SELECT t_to(''states'', %L)', s), '23514', 'an activation does not go from closing to ' || s, 'closing does not become ' || s)
  FROM unnest(ARRAY['reserved', 'active']) s;
SELECT throws_ok($$ SELECT t_begin('states', 'attach') $$, '23514',
  'a create or attach needs a reserved and wanted activation', 'no attach for a closing activation');
SELECT throws_ok($$ SELECT t_to('states', 'written_off') $$, '42501',
  'new row violates row-level security policy "written_off_by_operator" for table "robotelos_participations"',
  'the controller does not write an activation off');
SELECT t_settled('states');
SELECT throws_ok($$ SELECT t_to('states', 'ended') $$, '23514',
  t_check('robotelos_participations', 'robotelos_participations_ended_gone'), 'no end while the resource is present');
SELECT t_set('states', 'observed = ''unknown''');
SELECT throws_ok($$ SELECT t_to('states', 'ended') $$, '23514',
  t_check('robotelos_participations', 'robotelos_participations_ended_gone'), 'no end while the result is unknown');
SELECT t_set('states', 'observed = ''absent''');
SELECT throws_ok($$ SELECT t_set('states', 'state = ''ended'', ended_at = now()') $$, '23514',
  t_check('robotelos_participations', 'robotelos_participations_ended_gone'), 'no end while the assistant is wanted');
SELECT throws_ok(
  $$ SELECT t_set('states', 'state = ''ended'', wanted = ''absent'', ended_at = now(), operation = ''remove'', operation_deadline = now()') $$,
  '23514', t_check('robotelos_participations', 'robotelos_participations_ended_gone'), 'no end while an operation is on its way');
SELECT throws_ok($$ SELECT t_set('states', 'state = ''ended'', wanted = ''absent''') $$, '23514',
  t_check('robotelos_participations', 'robotelos_participations_ended_at_set'), 'an end has a time');
SELECT throws_ok($$ SELECT t_set('states', 'ended_at = now()') $$, '23514',
  t_check('robotelos_participations', 'robotelos_participations_ended_at_set'), 'no time without an end');
SELECT lives_ok($$ SELECT t_to('states', 'ended') $$, 'closing becomes ended');
SELECT throws_ok(format('SELECT t_to(''states'', %L)', s), '23514', 'an activation does not go from ended to ' || s, 'ended does not become ' || s)
  FROM unnest(ARRAY['reserved', 'active', 'closing', 'written_off']) s;

SELECT t_open('early');
SELECT throws_ok($$ SELECT t_to('early', 'written_off') $$, '23514',
  'an activation does not go from reserved to written_off', 'reserved is not written off');
SELECT throws_ok($$ SELECT t_set('early', 'state = ''active'', settle_after = clock_timestamp()') $$, '23514',
  t_check('robotelos_participations', 'robotelos_participations_active_present'), 'reserved does not become active without a resource');
SELECT lives_ok($$ SELECT t_to('early', 'ended') $$, 'when no operation was ever begun, reserved ends at once, without a settle time');

SELECT t_open('unsettled');
SELECT throws_ok($$ SELECT t_set('unsettled', 'state = ''active'', observed = ''present''') $$, '23514',
  t_check('robotelos_participations', 'robotelos_participations_active_settled'), 'reserved does not become active without a settle time');
SELECT lives_ok($$ SELECT t_set('unsettled', 'state = ''active'', observed = ''present'', settle_after = clock_timestamp()') $$,
  'reserved becomes active with a resource that was seen and a settle time');

-- written_off belongs to the operator, and the call stays blocked.
SELECT t_open('lost');
SELECT lives_ok($$ SELECT t_to('lost', 'closing') $$, 'reserved becomes closing');
RESET ROLE;
SELECT throws_ok($$ SELECT t_to('lost', 'written_off') $$, '23514', 'a write-off needs its record',
  'a privileged login writes nothing off without a record');
SELECT lives_ok($$ SELECT t_record('lost') $$, 'a privileged login writes a closing activation off through its record');
SELECT throws_ok(format('SELECT t_to(''lost'', %L)', s), '23514', 'an activation does not go from written_off to ' || s, 'written off does not become ' || s)
  FROM unnest(ARRAY['reserved', 'active', 'closing', 'ended']) s;
SET LOCAL ROLE robotelos_participation;
SELECT throws_ok($$ SELECT t_set('lost', 'checks = 1') $$, '42501',
  'new row violates row-level security policy "written_off_by_operator" for table "robotelos_participations"',
  'the controller changes nothing in a written-off activation');
SELECT throws_ok($$ SELECT t_join('lost', 'second') $$, '23505',
  'duplicate key value violates unique constraint "robotelos_participations_one_open"', 'a written-off activation still blocks its call');
SELECT lives_ok($$ SELECT t_set_call('lost', 'owner = '''', lease_until = NULL') $$, 'the owner gives back a call whose activation was written off');

-- An activation: operations and what was observed -------------------------------------------------------------------

SELECT t_open('ops');
SELECT throws_ok($$ SELECT t_set('ops', 'operation = ''remove''') $$, '23514',
  t_check('robotelos_participations', 'robotelos_participations_operation_has_deadline'), 'an operation has a deadline');
SELECT throws_ok($$ SELECT t_set('ops', 'operation_deadline = now()') $$, '23514',
  t_check('robotelos_participations', 'robotelos_participations_operation_has_deadline'), 'no deadline without an operation');
SELECT t_open('found');
SELECT t_set('found', 'observed = ''present''');
SELECT throws_ok(format('SELECT t_set(%L, %L)', name,
                        format('operation = %L, operation_epoch = 1, operation_deadline = clock_timestamp() + interval ''30 seconds'', ', op) || change), '23514',
  t_check('robotelos_participations', 'robotelos_participations_start_unsettled'), op || ': ' || why)
  FROM (VALUES ('ops', 'create'), ('found', 'attach')) o(name, op),
       (VALUES ('settle_after = clock_timestamp() + interval ''1 minute''', 'the result is unknown from the start'),
               ('observed = ''unknown''', 'there is a settle time'),
               ('observed = ''unknown'', settle_after = clock_timestamp() + interval ''20 seconds''', 'the settle time is not before the deadline'))
       v(change, why);
SELECT throws_ok(format('SELECT t_set(%L, %L)', name, format('operation = %L, operation_epoch = 1, observed = ''unknown'', operation_deadline = %s, '
                                                             'settle_after = clock_timestamp() + interval ''1 minute''', op, deadline)), '23514',
  'a create or attach begins only before its deadline', op || ' with the deadline ' || deadline)
  FROM (VALUES ('ops', 'create'), ('found', 'attach')) o(name, op),
       unnest(ARRAY['clock_timestamp()', 'clock_timestamp() - interval ''1 second''', '''-infinity''']) deadline;
SELECT throws_ok($$ SELECT t_begin('ops', 'attach') $$, '23514',
  'an attach begins only for a resource that was seen', 'no attach when nothing was created');
SELECT lives_ok($$ SELECT t_begin('ops', 'create') $$, 'a create for a reserved and wanted activation');
SELECT throws_ok($$ SELECT t_set('ops', 'observed = ''none'', operation = ''remove''') $$, '23514',
  'only the end of a create proves that nothing was left', 'a remove in place of the create proves nothing');
SELECT throws_ok($$ SELECT t_set('ops', 'operation_deadline = operation_deadline + interval ''1 millisecond''') $$, '23514',
  'a create begins only when nothing was created', 'a create on its way gets no other deadline');
SELECT throws_ok($$ SELECT t_begin('ops', 'attach') $$, '23514',
  'an attach begins only for a resource that was seen', 'no attach while the create is on its way');
SELECT lives_ok($$ SELECT t_finish('ops', 'none') $$, 'a create ends with the proof that it left nothing');
SELECT throws_ok($$ SELECT t_begin('ops', 'create') $$, '23514',
  'a create begins only after settle_after', 'no second create before the settle time of the first has passed');
SELECT t_settled('ops');
SELECT lives_ok($$ SELECT t_begin('ops', 'create') $$, 'a second create after the proof and the settle time');
SELECT lives_ok($$ SELECT t_finish('ops', 'unknown') $$, 'a create ends without a clear answer');
SELECT throws_ok($$ SELECT t_set('ops', 'observed = ''none''') $$, '23514',
  'only the end of a create proves that nothing was left', 'unknown does not become none after the end of the create');
SELECT throws_ok($$ SELECT t_begin('ops', 'attach') $$, '23514',
  'an attach begins only for a resource that was seen', 'an unclear create is not attached');
SELECT t_set('ops', 'observed = ''present''');
SELECT throws_ok($$ SELECT t_set('ops', 'observed = ''none''') $$, '23514',
  'only the end of a create proves that nothing was left', 'present does not become none');
SELECT throws_ok($$ SELECT t_begin('ops', 'create') $$, '23514',
  'a create begins only when nothing was created', 'no create for a resource that is there');
SELECT lives_ok($$ SELECT t_begin('ops', 'attach') $$, 'an attach after a look has shown the resource');
SELECT throws_ok($$ SELECT t_finish('ops', 'none') $$, '23514',
  'only the end of a create proves that nothing was left', 'the end of an attach does not prove it');
SELECT t_finish('ops', 'unknown');
SELECT throws_ok($$ SELECT t_begin('ops', 'attach') $$, '23514',
  'an attach begins only for a resource that was seen', 'an unclear attach is not repeated');
SELECT t_set('ops', 'observed = ''present''');
SELECT lives_ok($$ SELECT t_begin('ops', 'attach') $$, 'an attach is repeated after another look');
SELECT t_finish('ops', 'present');
SELECT throws_ok($$ SELECT t_set('ops', 'settle_after = settle_after - interval ''1 second''') $$, '23514',
  'settle_after never falls and is never removed', 'the settle time does not fall');
SELECT throws_ok($$ SELECT t_set('ops', 'settle_after = NULL') $$, '23514',
  'settle_after never falls and is never removed', 'the settle time is not removed');
SELECT lives_ok($$ SELECT t_set('ops', 'settle_after = settle_after + interval ''1 second''') $$, 'the settle time grows');

-- A wish for absence while the create is on its way. After it nobody gives the create more time or another sender.
SELECT t_open('during');
SELECT t_begin('during', 'create');
SELECT lives_ok($$ SELECT t_set('during', 'wanted = ''absent''') $$, 'the wish becomes absent while the create is on its way');
SELECT throws_ok($$ SELECT t_set('during', 'operation_deadline = operation_deadline + interval ''1 millisecond''') $$, '23514',
  'a create or attach needs a reserved and wanted activation', 'the create of an unwanted activation gets no other deadline');
SELECT throws_ok($$ SELECT t_set('during', 'operation_epoch = 7') $$, '23514',
  'a create or attach needs a reserved and wanted activation', 'the create of an unwanted activation gets no other sender');

-- The end waits for the settle time, whatever was observed.
SELECT t_open('settle');
SELECT t_begin('settle', 'create', '1 hour');
SELECT t_finish('settle', 'absent');
SELECT throws_ok($$ SELECT t_to('settle', 'ended') $$, '23514', 'an activation ends only after settle_after', 'an early absence does not end the activation');
SELECT t_open('settled');
SELECT t_begin('settled', 'create');
SELECT t_finish('settled', 'absent');
SELECT t_open('proven');
SELECT t_begin('proven', 'create');
SELECT t_finish('proven', 'none');
SELECT throws_ok($$ SELECT t_to('proven', 'ended') $$, '23514', 'an activation ends only after settle_after',
  'a create that left nothing does not end the activation before the settle time');
SELECT t_settled('settled');
SELECT lives_ok($$ SELECT t_to('settled', 'ended') $$, 'an absence after the settle time ends the activation');
SELECT t_settled('proven');
SELECT lives_ok($$ SELECT t_to('proven', 'ended') $$, 'a create that left nothing ends the activation after the settle time');

-- Only a call with an owner whose lease runs ------------------------------------------------------------------------

SELECT t_first('free', 0, (SELECT epoch FROM robotelos_participation_store), '');
SELECT throws_ok($$ SELECT t_join('free') $$, '23514',
  'a new activation needs a call with an owner whose lease runs', 'no activation in a call without an owner');
SELECT lives_ok($$ SELECT t_take('free', 'owner-1', 1); SELECT t_join('free') $$, 'an activation in the same call when it has an owner');
SELECT t_call('late');
SELECT t_lapse('late');
SELECT throws_ok($$ SELECT t_join('late') $$, '23514',
  'a new activation needs a call with an owner whose lease runs', 'no activation after the lease has ended');

-- Three activations on their way in, and one in the call. Then the lease of each owner ends.
SELECT t_open('late1');
SELECT t_open('late2');
SELECT t_set('late2', 'observed = ''present''');
SELECT t_open('late3');
SELECT t_begin('late3', 'create');
SELECT t_finish('late3', 'present');
SELECT t_active('late4');
SELECT t_lapse(n) FROM unnest(ARRAY['late1', 'late2', 'late3', 'late4']) n;
SELECT throws_ok($$ SELECT t_begin('late1', 'create') $$, '23514',
  'a call without an owner whose lease runs can only be cleaned up', 'no create after the lease has ended');
SELECT throws_ok($$ SELECT t_begin('late2', 'attach') $$, '23514',
  'a call without an owner whose lease runs can only be cleaned up', 'no attach after the lease has ended');
SELECT throws_ok($$ SELECT t_to('late3', 'active') $$, '23514',
  'a call without an owner whose lease runs can only be cleaned up', 'no activation becomes active after the lease has ended');
SELECT lives_ok($$ SELECT t_set('late4', 'wanted = ''absent''') $$, 'the wish becomes absent after the lease has ended');
SELECT lives_ok($$ SELECT t_to('late4', 'closing') $$, 'an activation closes after the lease has ended');
SELECT lives_ok(
  $$ SELECT t_set('late4', 'operation = ''remove'', operation_deadline = clock_timestamp() + interval ''1 second'''); SELECT t_finish('late4', 'absent') $$,
  'a resource is removed after the lease has ended');
SELECT t_settled('late4');
SELECT lives_ok($$ SELECT t_to('late4', 'ended') $$, 'an activation ends after the lease has ended');
SELECT lives_ok($$ SELECT t_set_call('late1', 'lease_until = clock_timestamp() + interval ''1 minute'''); SELECT t_begin('late1', 'create') $$,
  'a create when the lease runs again');
SELECT lives_ok($$ SELECT t_set_call('late3', 'lease_until = clock_timestamp() + interval ''1 minute'''); SELECT t_to('late3', 'active') $$,
  'an activation becomes active when the lease runs again');

-- A create or attach only with the epoch of the call as its sender.
SELECT t_call(n), t_lapse(n), t_take(n, 'owner-2', 2), t_join(n) FROM unnest(ARRAY['sender1', 'sender2']) n;
SELECT t_set('sender2', 'observed = ''present''');
SELECT throws_ok(format('SELECT t_set(%L, %L)', name, format('operation = %L, operation_epoch = %s, observed = ''unknown'', '
                        'operation_deadline = clock_timestamp() + interval ''1 minute'', settle_after = clock_timestamp() + interval ''2 minutes''', op, e)),
  '23514', 'only the current epoch of a call brings an assistant in', op || ' with epoch ' || e || ' in a call with epoch 2')
  FROM (VALUES ('sender1', 'create'), ('sender2', 'attach')) o(name, op), unnest(ARRAY[1, 3]) e;
SELECT lives_ok(format('SELECT t_begin(%L, %L)', name, op), op || ' with the epoch of the call')
  FROM (VALUES ('sender1', 'create'), ('sender2', 'attach')) o(name, op);

-- Only the owner that reserved an activation brings it in -----------------------------------------------------------
-- The owner epoch is the epoch of the call at the reservation. After a takeover the new owner can only remove the activation,
-- whatever it writes into operation_epoch.

-- How it is set, and that it stays.
SELECT t_call('reserve');
SELECT throws_ok(format('SELECT t_start(''reserve'', %L)', change), '23514',
  'a new activation carries the epoch of its call', 'no activation in a call with epoch 1 and the owner epoch ' || why)
  FROM (VALUES ('{"resource_id": "rbt-reserve0", "owner_epoch": 0}', '0'), ('{"resource_id": "rbt-reserve2", "owner_epoch": 2}', '2'),
               ('{"resource_id": "rbt-reserve3", "owner_epoch": null}', 'NULL')) v(change, why);
SELECT t_lapse('reserve'), t_take('reserve', 'owner-2', 2);
SELECT throws_ok($$ SELECT t_start('reserve', '{"resource_id": "rbt-reserve1", "owner_epoch": 1}') $$, '23514',
  'a new activation carries the epoch of its call', 'no activation with the epoch of the owner before');
SELECT lives_ok($$ SELECT t_start('reserve', '{"owner_epoch": 2, "resource_id": "rbt-reserve"}') $$, 'a new activation with the epoch of its call');
SELECT throws_ok($$ SELECT t_set('reserve', 'owner_epoch = 2', 'start') $$, '42501',
  'permission denied for table robotelos_participations', 'the controller does not write the owner epoch');
RESET ROLE;
SELECT throws_ok(format('SELECT t_set(''reserve'', ''owner_epoch = %s'', ''start'')', e), '23514',
  'the owner epoch of an activation never changes', 'a privileged login does not change the owner epoch to ' || e)
  FROM unnest(ARRAY['1', '3', 'NULL']) e;
SELECT lives_ok($$ SELECT t_set('reserve', 'owner_epoch = owner_epoch, checks = 1', 'start') $$, 'an update that leaves the owner epoch as it is');
SET LOCAL ROLE robotelos_participation;

-- The normal join: the owner renews its lease and the permission between the steps, and its epoch stays.
SELECT lives_ok($$ SELECT t_open('steady') $$, 'the owner reserves');
SELECT lives_ok($$ SELECT t_renew('steady'); SELECT t_begin('steady', 'create'); SELECT t_renew('steady'); SELECT t_finish('steady', 'present') $$,
  'it renews before and during the create');
SELECT lives_ok($$ SELECT t_renew('steady'); SELECT t_begin('steady', 'attach'); SELECT t_renew('steady'); SELECT t_finish('steady', 'present') $$,
  'it renews before and during the attach');
SELECT lives_ok($$ SELECT t_renew('steady'); SELECT t_to('steady', 'active'); SELECT t_renew('steady') $$, 'the assistant comes in, and the owner renews again');

-- Five activations in different steps. Then another owner takes each call.
SELECT t_open('taken0');
SELECT t_open('taken1');
SELECT t_set('taken1', 'observed = ''present''');
SELECT t_open('taken2');
SELECT t_begin('taken2', 'create');
SELECT t_finish('taken2', 'present');
SELECT t_active('taken3');
SELECT t_open('taken4');
SELECT t_begin('taken4', 'create');
SELECT t_lapse(n), t_take(n, 'owner-2', 2) FROM unnest(ARRAY['taken0', 'taken1', 'taken2', 'taken3', 'taken4']) n;
SELECT throws_ok($$ SELECT t_begin('taken0', 'create') $$, '23514',
  'only the owner that reserved an activation brings it in', 'the new owner does not create for the old activation');
SELECT throws_ok($$ SELECT t_begin('taken1', 'attach') $$, '23514',
  'only the owner that reserved an activation brings it in', 'the new owner does not attach the old resource');
SELECT throws_ok($$ SELECT t_to('taken2', 'active') $$, '23514',
  'only the owner that reserved an activation brings it in', 'the new owner does not make the old assistant active');
SELECT throws_ok($$ SELECT t_set('taken2', 'state = ''active'', operation_epoch = 2') $$, '23514',
  'only the owner that reserved an activation brings it in', 'nor with its own epoch in the same update');
SELECT lives_ok($$ SELECT t_set('taken2', 'operation_epoch = 2') $$, 'the new owner writes its epoch into the old activation');
SELECT throws_ok($$ SELECT t_to('taken2', 'active') $$, '23514',
  'only the owner that reserved an activation brings it in', 'and still does not make it active');
SELECT throws_ok($$ SELECT t_set('taken4', 'operation_epoch = 2') $$, '23514',
  'only the owner that reserved an activation brings it in', 'the new owner does not adopt a create that is on its way');
SELECT throws_ok(format('SELECT t_set(%L, ''permission_until = permission_until + interval ''''1 second'''''')', n), '23514',
  'the permission grows only for the owner that reserved the activation', 'the permission of the ' || why || ' does not grow after a takeover')
  FROM (VALUES ('taken0', 'reserved activation'), ('taken3', 'active assistant')) v(n, why);
SELECT lives_ok($$ SELECT t_set('taken3', 'permission_until = permission_until - interval ''1 second''') $$, 'the permission shrinks after a takeover');

-- Nothing is stuck: the new owner removes each of them, and a new activation can follow.
SELECT lives_ok($$ SELECT t_to('taken0', 'ended') $$, 'the old activation without a create ends at once');
SELECT lives_ok(format('SELECT t_set(%L, ''wanted = ''''absent'''', state = ''''closing'''', operation = ''''remove'''', operation_epoch = 2, '
                       'operation_deadline = clock_timestamp() + interval ''''5 seconds''''''); SELECT t_finish(%L, ''absent'')', n, n),
  'the new owner removes the ' || why)
  FROM (VALUES ('taken1', 'resource that was seen'), ('taken2', 'created resource'), ('taken3', 'active assistant'), ('taken4', 'open create')) v(n, why);
SELECT t_settled(n) FROM unnest(ARRAY['taken1', 'taken2', 'taken3', 'taken4']) n;
SELECT lives_ok(format('SELECT t_to(%L, ''ended''); SELECT t_join(%L, ''two'')', n, n), n || ' ends, and a new activation follows')
  FROM unnest(ARRAY['taken1', 'taken2', 'taken3', 'taken4']) n;

-- The epoch counts, not the name: an owner that raises its own epoch gives its activation up too.
SELECT t_open('raised');
SELECT t_set_call('raised', 'epoch = 2');
SELECT throws_ok($$ SELECT t_begin('raised', 'create') $$, '23514',
  'only the owner that reserved an activation brings it in', 'no create after the same owner raised the epoch');
SELECT lives_ok($$ SELECT t_to('raised', 'ended') $$, 'it can only end it');

-- The guard does not see the call --------------------------------------------------------------------------------------
-- The account is switched inside one UPDATE, as for the calls above. A call that is not visible counts as one that allows nothing.

SELECT t_open(n || i) FROM unnest(ARRAY['dark-grow', 'dark-create', 'dark-active', 'dark-end']) n, generate_series(1, 2) i;
SELECT t_begin('dark-active' || i, 'create'), t_finish('dark-active' || i, 'present') FROM generate_series(1, 2) i;
CREATE TEMPORARY TABLE dark (name text, change text, refusal text);
INSERT INTO dark VALUES
  ('dark-grow', 'permission_until = permission_until + interval ''1 second''', 'the permission does not grow in a call of an older store epoch'),
  ('dark-create', 'operation = ''create'', operation_epoch = 1, observed = ''unknown'', operation_deadline = clock_timestamp() + interval ''1 second'', '
                  'settle_after = clock_timestamp() + interval ''1 second''', 'a call of an older store epoch can only be cleaned up'),
  ('dark-active', 'state = ''active''', 'a call of an older store epoch can only be cleaned up'),
  ('dark-end', 'state = ''ended'', wanted = ''absent'', ended_at = now()', 'an activation of an older store epoch ends only when its resource is absent');
SELECT throws_ok(format('SELECT t_pair(''robotelos_participations'', %L, %L, ''b'')', name, change), '23514', refusal,
                 name || ': refused when the guard does not see the call') FROM dark;
SELECT set_config('robotelos.account_id', 'a', true);
SELECT lives_ok(format('SELECT t_pair(''robotelos_participations'', %L, %L, ''a'')', name, change), name || ': allowed when it sees the call') FROM dark;

-- No time without an end --------------------------------------------------------------------------------------------

SELECT t_open('bounds');
SELECT lives_ok($$ SELECT t_set_call('bounds', 'lease_until = clock_timestamp() + interval ''1 hour''') $$, 'a lease of one hour');
SELECT throws_ok(format('SELECT t_set_call(''bounds'', %L)', 'lease_until = ' || t), '23514',
  'lease_until is at most one hour from now', 'lease_until is not ' || t)
  FROM unnest(ARRAY['clock_timestamp() + interval ''61 minutes''', '''infinity''']) t;
SELECT lives_ok(format('SELECT t_set(''bounds'', %L)', change || 'clock_timestamp() + interval ''1 hour'''), col || ' in one hour')
  FROM (VALUES ('permission_until', 'permission_until = '), ('next_check', 'next_check = '), ('settle_after', 'settle_after = '),
               ('operation_deadline', 'operation = ''remove'', operation_deadline = ')) v(col, change);
SELECT throws_ok(format('SELECT t_set(''bounds'', %L)', change || t), '23514', col || ' is at most one hour from now', col || ' is not ' || t)
  FROM (VALUES ('permission_until', 'permission_until = '), ('next_check', 'next_check = '), ('settle_after', 'settle_after = '),
               ('operation_deadline', 'operation = ''remove'', operation_deadline = ')) v(col, change),
       unnest(ARRAY['clock_timestamp() + interval ''61 minutes''', '''infinity''']) t;
SELECT lives_ok($$ SELECT t_first('bounds1', 1, (SELECT epoch FROM robotelos_participation_store), 'owner-1', '1 hour') $$, 'a new call with a lease of one hour');
SELECT throws_ok($$ SELECT t_first('bounds2', 1, (SELECT epoch FROM robotelos_participation_store), 'owner-1', '61 minutes') $$, '23514',
  'lease_until is at most one hour from now', 'no new call with a longer lease');
SELECT throws_ok(format('SELECT t_start(''bounds1'', jsonb_build_object(%L, ''infinity''))', col), '23514',
  col || ' is at most one hour from now', 'a new activation: ' || col || ' has an end')
  FROM unnest(ARRAY['permission_until', 'next_check', 'settle_after']) col;
SELECT lives_ok($$ SELECT t_start('bounds1', jsonb_build_object('resource_id', 'rbt-bounds', 'permission_until', clock_timestamp() + interval '1 hour',
                                                                'next_check', clock_timestamp() + interval '1 hour',
                                                                'settle_after', clock_timestamp() + interval '1 hour')) $$,
  'a new activation with times in one hour');
-- A time beyond the bound that is already there, for example because the clock was set back, does not block the row.
RESET ROLE;
ALTER TABLE robotelos_participations DISABLE TRIGGER robotelos_participations_guard;
ALTER TABLE robotelos_participation_calls DISABLE TRIGGER robotelos_participation_calls_guard;
SELECT t_set('bounds', 'permission_until = ''infinity'', next_check = ''infinity'', settle_after = ''infinity'', operation_deadline = ''infinity''');
SELECT t_set_call('bounds', 'lease_until = ''infinity''');
ALTER TABLE robotelos_participations ENABLE TRIGGER robotelos_participations_guard;
ALTER TABLE robotelos_participation_calls ENABLE TRIGGER robotelos_participation_calls_guard;
SET LOCAL ROLE robotelos_participation;
SELECT lives_ok($$ SELECT t_set('bounds', 'checks = checks + 1') $$, 'an activation changes while its times stay as they are');
SELECT lives_ok($$ SELECT t_set_call('bounds', 'event_cursor = ''next''') $$, 'a call changes while its lease stays as it is');

-- The isolation level (the attempts are at the start of the file) ---------------------------------------------------

SELECT is(current_setting('robotelos_test.call'), 'the participation tables are written only under read committed', 'no call under repeatable read');
SELECT is(current_setting('robotelos_test.activation'), 'the participation tables are written only under read committed',
  'no activation under repeatable read');
SELECT is(current_setting('robotelos_test.serializable'), 'the participation tables are written only under read committed', 'no call under serializable');

-- The sweeper -------------------------------------------------------------------------------------------------------

RESET ROLE;
SET LOCAL ROLE robotelos_participation_sweeper;
SELECT set_config('robotelos.account_id', '', true);
SELECT set_eq($$ SELECT account_id FROM robotelos_participations WHERE call_id = 'call-0000000000-shared' $$, ARRAY['a', 'b'],
  'the sweeper finds the open activations of all accounts');
SELECT set_eq($$ SELECT account_id FROM robotelos_participation_calls WHERE call_id = 'call-0000000000-shared' AND lease_until > clock_timestamp() $$,
  ARRAY['a', 'b'], 'the sweeper sees the leases of all accounts');
SELECT is_empty($$ SELECT 1 FROM robotelos_participations WHERE state = 'ended' $$, 'the sweeper does not see an ended activation');
SELECT isnt_empty($$ SELECT 1 FROM robotelos_participations WHERE state = 'written_off' $$, 'the sweeper sees a written-off activation');
SELECT throws_ok($$ SELECT principal FROM robotelos_participations $$, '42501',
  'permission denied for table robotelos_participations', 'the sweeper does not read who asked');
SELECT throws_ok($$ UPDATE robotelos_participations SET wanted = 'absent' $$, '42501',
  'permission denied for table robotelos_participations', 'the sweeper changes no activation');
SELECT throws_ok($$ UPDATE robotelos_participation_calls SET owner = 'sweeper' $$, '42501',
  'permission denied for table robotelos_participation_calls', 'the sweeper claims no call');
SELECT throws_ok($$ UPDATE robotelos_participation_store SET rotated_at = now() $$, '42501',
  'permission denied for table robotelos_participation_store', 'the sweeper does not change the store epoch');

-- Trace 1: join and leave -------------------------------------------------------------------------------------------
-- The settle times of the traces are short and real: t_settled waits for them.

RESET ROLE;
SET LOCAL ROLE robotelos_participation;
SELECT set_config('robotelos.account_id', 'a', true);

SELECT lives_ok(
  $$ SELECT t_open('trace1'); SELECT t_begin('trace1', 'create'); SELECT t_finish('trace1', 'present');
     SELECT t_begin('trace1', 'attach'); SELECT t_finish('trace1', 'present'); SELECT t_to('trace1', 'active') $$,
  'trace 1: the assistant joins');
SELECT lives_ok(
  $$ SELECT t_set('trace1', 'wanted = ''absent'', state = ''closing'', operation = ''remove'', operation_deadline = clock_timestamp() + interval ''5 seconds''');
     SELECT t_finish('trace1', 'absent') $$,
  'trace 1: it is dismissed and removed');
SELECT throws_ok($$ SELECT t_to('trace1', 'ended') $$, '23514', 'an activation ends only after settle_after', 'trace 1: the absence does not count yet');
SELECT t_settled('trace1');
SELECT lives_ok($$ SELECT t_to('trace1', 'ended'); SELECT t_set_call('trace1', 'owner = '''', lease_until = NULL') $$,
  'trace 1: it ends, and the owner gives the call back');
SELECT lives_ok(
  $$ SELECT t_take('trace1', 'owner-2', 2); SELECT t_join('trace1', 'two') $$,
  'trace 1: a new invitation in the same call');

-- Trace 2: the owner stops during the create; another one takes over and removes ------------------------------------

SELECT t_open('trace2');
SELECT t_begin('trace2', 'create');
SELECT throws_ok($$ SELECT t_take('trace2', 'owner-2', 2) $$, '23514',
  'a call gets another owner only after the lease of the old one has ended', 'trace 2: nobody takes the call while the lease runs');
SELECT t_lapse('trace2');
SELECT lives_ok(
  $$ SELECT t_take('trace2', 'owner-2', 2); SELECT t_to('trace2', 'closing') $$,
  'trace 2: the new owner closes the activation while the create is open');
SELECT throws_ok($$ SELECT t_begin('trace2', 'create') $$, '23514',
  'a create or attach needs a reserved and wanted activation', 'trace 2: the new owner does not repeat the create');
SELECT throws_ok($$ SELECT t_join('trace2', 'two') $$, '23505',
  'duplicate key value violates unique constraint "robotelos_participations_one_open"', 'trace 2: no second assistant while the first is uncertain');
SELECT lives_ok(
  $$ SELECT t_set('trace2', 'operation = ''remove'', operation_epoch = 2, operation_deadline = clock_timestamp() + interval ''5 seconds''');
     SELECT t_finish('trace2', 'absent') $$,
  'trace 2: the new owner removes the resource');
SELECT throws_ok($$ SELECT t_to('trace2', 'ended') $$, '23514', 'an activation ends only after settle_after', 'trace 2: a late create can still follow');
SELECT t_settled('trace2');
SELECT lives_ok($$ SELECT t_to('trace2', 'ended'); SELECT t_join('trace2', 'two') $$,
  'trace 2: after the settle time it ends, and a new assistant can join');

-- Refused trace 1: an unclear create is repeated, and the proof of the second one is taken for the first ------------

SELECT t_open('repeat');
SELECT t_begin('repeat', 'create');
SELECT t_finish('repeat', 'unknown');
SELECT throws_ok($$ SELECT t_begin('repeat', 'create') $$, '23514',
  'a create begins only when nothing was created', 'refused trace 1: no second create after an unclear one');
SELECT throws_ok($$ SELECT t_set('repeat', 'observed = ''none''') $$, '23514',
  'only the end of a create proves that nothing was left', 'refused trace 1: so nothing proves that nothing was left');
SELECT t_settled('repeat');
SELECT throws_ok($$ SELECT t_begin('repeat', 'create') $$, '23514',
  'a create begins only when nothing was created', 'refused trace 1: also not after the settle time');
SELECT throws_ok($$ SELECT t_to('repeat', 'ended') $$, '23514',
  t_check('robotelos_participations', 'robotelos_participations_ended_gone'), 'refused trace 1: the activation does not end');
SELECT throws_ok($$ SELECT t_join('repeat', 'two') $$, '23505',
  'duplicate key value violates unique constraint "robotelos_participations_one_open"', 'refused trace 1: no second assistant');
SELECT lives_ok(
  $$ SELECT t_set('repeat', 'observed = ''absent'''); SELECT t_to('repeat', 'ended'); SELECT t_join('repeat', 'two') $$,
  'refused trace 1: the way out is a look that shows the absence');

-- Refused trace 2: a new owner finishes the unclear create of the old one with "none" and starts again at once ------

SELECT t_open('hurry');
SELECT t_begin('hurry', 'create');
SELECT t_lapse('hurry');
SELECT lives_ok($$ SELECT t_take('hurry', 'owner-2', 2); SELECT t_finish('hurry', 'none') $$,
  'refused trace 2: the new owner finds nothing and finishes the create');
SELECT throws_ok($$ SELECT t_begin('hurry', 'create') $$, '23514',
  'only the owner that reserved an activation brings it in', 'refused trace 2: the new owner does not create for the old activation');
SELECT throws_ok($$ SELECT t_to('hurry', 'ended') $$, '23514',
  'an activation ends only after settle_after', 'refused trace 2: the activation does not end at once');
SELECT throws_ok($$ SELECT t_join('hurry', 'two') $$, '23505',
  'duplicate key value violates unique constraint "robotelos_participations_one_open"', 'refused trace 2: no second assistant');
SELECT t_settled('hurry');
SELECT lives_ok($$ SELECT t_to('hurry', 'ended'); SELECT t_join('hurry', 'two') $$,
  'refused trace 2: after the settle time it ends, and a new assistant can join');

-- Refused trace 3: an assistant in a call that nobody owns ----------------------------------------------------------

SELECT t_call('ownerless');
SELECT t_set_call('ownerless', 'owner = '''', lease_until = NULL');
SELECT throws_ok($$ SELECT t_join('ownerless') $$, '23514',
  'a new activation needs a call with an owner whose lease runs', 'refused trace 3: no activation after the call was given back');
SELECT lives_ok($$ SELECT t_take('ownerless', 'owner-1', 2); SELECT t_join('ownerless') $$, 'refused trace 3: somebody has to take the call first');
SELECT throws_ok($$ SELECT t_set_call('ownerless', 'owner = '''', lease_until = NULL') $$, '23514',
  'a call keeps its owner while an activation is open', 'refused trace 3: and keeps it while the assistant is there');

-- Trace 4: dismissal during the create (before trace 3, which makes every call an old one) --------------------------

SELECT t_open('trace4');
SELECT t_begin('trace4', 'create');
SELECT t_set('trace4', 'wanted = ''absent''');
SELECT lives_ok($$ SELECT t_finish('trace4', 'present') $$, 'trace 4: the create still reports its result');
SELECT throws_ok($$ SELECT t_begin('trace4', 'attach') $$, '23514',
  'a create or attach needs a reserved and wanted activation', 'trace 4: the dismissed assistant is not attached');
SELECT lives_ok(
  $$ SELECT t_set('trace4', 'state = ''closing'', operation = ''remove'', operation_deadline = clock_timestamp() + interval ''5 seconds''');
     SELECT t_finish('trace4', 'absent') $$,
  'trace 4: it is removed');
SELECT t_settled('trace4');
SELECT lives_ok($$ SELECT t_to('trace4', 'ended'); SELECT t_set_call('trace4', 'owner = '''', lease_until = NULL') $$,
  'trace 4: it ends, and the owner gives the call back');

-- Trace 3: the database is restored while an activation is open -----------------------------------------------------
-- With it the rules for a call of an older store epoch. The permission grows before the restore and not after it.

SELECT t_active('trace3');
SELECT t_open('creating');
SELECT t_begin('creating', 'create');
SELECT t_open('waiting');
SELECT t_open('seen');
SELECT t_set('seen', 'observed = ''present''');
SELECT t_call('idle');
SELECT t_call('old1'), t_call('old2'), t_call('stale1');
SELECT t_open('stale2');
SELECT lives_ok($$ SELECT t_set('trace3', 'permission_until = permission_until + interval ''1 second''') $$,
  'the permission grows while the store epoch is current');
SELECT throws_ok($$ SELECT t_set('creating', 'operation_epoch = operation_epoch + 1') $$, '23514',
  'only the current epoch of a call brings an assistant in', 'a create on its way gets no other sender');

-- What the operator does after a restore.
RESET ROLE;
UPDATE robotelos_participation_store SET epoch = gen_random_uuid(), rotated_at = now();
SET LOCAL ROLE robotelos_participation;

SELECT throws_ok($$ SELECT t_set_call('trace3', 'epoch = 2, store_epoch = (SELECT epoch FROM robotelos_participation_store)') $$, '23514',
  'the store epoch of a call changes only when every activation has ended', 'trace 3: the open activation keeps the call in the old store epoch');
SELECT t_lapse('trace3');
SELECT lives_ok($$ SELECT t_take('trace3', 'owner-2', 2) $$,
  'trace 3: a new owner takes the old call to clean up');
SELECT throws_ok($$ SELECT t_set('trace3', 'permission_until = permission_until + interval ''1 second''') $$, '23514',
  'the permission does not grow in a call of an older store epoch', 'trace 3: the permission does not grow');
SELECT lives_ok($$ SELECT t_set('trace3', 'permission_until = permission_until - interval ''1 second''') $$, 'trace 3: the permission can shrink');
SELECT lives_ok(
  $$ SELECT t_set('trace3', 'state = ''closing'', operation = ''remove'', operation_epoch = 2, operation_deadline = now()');
     SELECT t_finish('trace3', 'absent') $$,
  'trace 3: the new owner closes and removes');
SELECT t_settled('trace3');
SELECT lives_ok($$ SELECT t_to('trace3', 'ended') $$, 'trace 3: the old activation ends');
SELECT throws_ok($$ SELECT t_join('trace3', 'two') $$, '23514',
  'a new activation needs a call of the current store epoch', 'trace 3: no new activation before the call has the current store epoch');
SELECT throws_ok($$ SELECT t_set_call('trace3', 'store_epoch = (SELECT epoch FROM robotelos_participation_store)') $$, '23514',
  'the store epoch of a call changes only with a higher epoch', 'trace 3: the current store epoch needs a higher epoch');
SELECT throws_ok($$ SELECT t_set_call('trace3', 'epoch = 3, store_epoch = gen_random_uuid()') $$, '23514',
  'the store epoch of a call changes only to the current one', 'trace 3: no invented store epoch');
SELECT lives_ok(
  $$ SELECT t_set_call('trace3', 'epoch = 3, store_epoch = (SELECT epoch FROM robotelos_participation_store)'); SELECT t_join('trace3', 'two') $$,
  'trace 3: the call gets the current store epoch, and a new activation starts in the same call');

SELECT throws_ok($$ SELECT t_begin('waiting', 'create') $$, '23514',
  'a call of an older store epoch can only be cleaned up', 'no create in an old call');
SELECT throws_ok($$ SELECT t_begin('seen', 'attach') $$, '23514',
  'a call of an older store epoch can only be cleaned up', 'no attach in an old call');
SELECT throws_ok($$ SELECT t_set('creating', 'operation_epoch = operation_epoch + 1') $$, '23514',
  'a call of an older store epoch can only be cleaned up', 'a create in an old call gets no other sender');
SELECT throws_ok($$ SELECT t_set('seen', 'state = ''active'', settle_after = clock_timestamp()') $$, '23514',
  'a call of an older store epoch can only be cleaned up', 'no activation of an old call becomes active');
SELECT throws_ok($$ SELECT t_to('waiting', 'ended') $$, '23514',
  'an activation of an older store epoch ends only when its resource is absent', 'in an old call "none" does not end the activation');
SELECT lives_ok(
  $$ SELECT t_set('waiting', 'operation = ''remove'', operation_deadline = now()'); SELECT t_finish('waiting', 'absent'); SELECT t_to('waiting', 'ended') $$,
  'in an old call an activation ends when its resource is absent');
SELECT lives_ok($$ SELECT t_to('creating', 'closing'); SELECT t_finish('creating', 'none') $$, 'the create of an old call can end');
SELECT lives_ok($$ SELECT t_set_call('idle', 'epoch = 2, store_epoch = (SELECT epoch FROM robotelos_participation_store)') $$,
  'an old call without an activation gets the current store epoch');
SELECT lives_ok($$ SELECT t_pair('robotelos_participation_calls', 'old', 'epoch = 2, store_epoch = (SELECT epoch FROM robotelos_participation_store)', 'a') $$,
  'two old calls get the current store epoch in one update');
SELECT throws_ok($$ SELECT t_pair('robotelos_participation_calls', 'stale', 'epoch = 2, store_epoch = (SELECT epoch FROM robotelos_participation_store)', 'b') $$,
  '23514', 'a call that the caller does not see keeps its owner and its store epoch', 'nor when the account is switched inside the update');
SELECT set_config('robotelos.account_id', 'a', true);

-- A temporary table with the name of the store, holding the old epoch, does not deceive the guards: their search path is fixed.
-- The plans are discarded, because a plan made before the temporary table would not look at it.
CREATE TEMPORARY TABLE robotelos_participation_store AS
    SELECT store_epoch AS epoch FROM robotelos_participation_calls WHERE call_id = 'call-0000000000-waiting';
DISCARD PLANS;
SELECT throws_ok($$ SELECT t_first('forged', 1, (SELECT epoch FROM pg_temp.robotelos_participation_store)) $$, '23514',
  'a new call needs the current store epoch', 'a temporary table does not stand in for the store epoch of a new call');
SELECT throws_ok($$ SELECT t_join('waiting', 'two') $$, '23514',
  'a new activation needs a call of the current store epoch', 'nor for the store epoch of a new activation');
DROP TABLE pg_temp.robotelos_participation_store;

-- The operator --------------------------------------------------------------------------------------------------------
-- Only a record writes an activation off, and the record needs a closing activation whose settle time has passed. The operator
-- reads the open activations of every account and changes nothing but that one state.

RESET ROLE;
SELECT has_role('robotelos_participation_operator');
SELECT is_empty(
  $$ SELECT rolname FROM pg_roles WHERE rolname = 'robotelos_participation_operator'
        AND (rolcanlogin OR rolsuper OR rolbypassrls OR rolcreaterole OR rolcreatedb OR rolreplication) $$,
  'the operator role cannot log in, is no superuser, bypasses no row level security and manages no role or database');
SELECT is_empty(
  $$ SELECT 1 FROM pg_auth_members m JOIN pg_roles r ON r.oid = m.member WHERE r.rolname = 'robotelos_participation_operator' $$,
  'the operator role is a member of no other role');
SELECT ok(has_schema_privilege('robotelos_participation_operator', current_schema(), 'USAGE'), 'the operator uses the schema');
SELECT columns_are('robotelos_participation_write_offs', ARRAY['account_id', 'call_id', 'generation', 'activation_id', 'operator_name',
  'reason', 'login', 'written_off_at']);
SELECT table_privs_are('robotelos_participation_write_offs', 'robotelos_participation_operator', ARRAY['SELECT']);
SELECT set_eq($$ SELECT t_columns('robotelos_participation_operator', 'robotelos_participation_write_offs', 'INSERT') $$,
  ARRAY['account_id', 'call_id', 'generation', 'activation_id', 'operator_name', 'reason'],
  'the operator writes six columns of a record: the login and the time are always the defaults');
SELECT is_empty(
  $$ SELECT 1 WHERE has_any_column_privilege('robotelos_participation_operator', 'robotelos_participation_write_offs', 'UPDATE')
        OR has_table_privilege('robotelos_participation_operator', 'robotelos_participation_write_offs', 'DELETE, TRUNCATE, REFERENCES, TRIGGER') $$,
  'nobody changes or deletes a record: the operator has no such right');
SELECT is_empty(
  $$ SELECT w.rolname FROM pg_roles w
      WHERE w.rolname LIKE 'robotelos\_%' AND NOT w.rolsuper AND w.rolname <> 'robotelos_participation_operator'
        AND (has_table_privilege(w.oid, 'robotelos_participation_write_offs', 'SELECT, INSERT, UPDATE, DELETE, TRUNCATE, REFERENCES, TRIGGER')
             OR has_any_column_privilege(w.oid, 'robotelos_participation_write_offs', 'SELECT, INSERT, UPDATE, REFERENCES')) $$,
  'no other role, not the controller and not the sweeper, has a right on the records');
SELECT set_eq($$ SELECT t_columns('robotelos_participation_operator', 'robotelos_participations', 'SELECT') $$,
  ARRAY['account_id', 'call_id', 'generation', 'activation_id', 'provider', 'resource_id', 'state', 'wanted', 'observed', 'operation',
        'settle_after', 'next_check', 'checks', 'created_at', 'updated_at', 'closing_at'],
  'what the operator reads of an activation: not who asked, the agent, the audience, the grant or the digest');
SELECT set_eq($$ SELECT t_columns('robotelos_participation_operator', 'robotelos_participations', 'UPDATE') $$,
  ARRAY['state', 'updated_at'], 'the operator changes the state of an activation and nothing else');
SELECT table_privs_are('robotelos_participations', 'robotelos_participation_operator', ARRAY[]::text[]);
SELECT table_privs_are('robotelos_participation_calls', 'robotelos_participation_operator', ARRAY['SELECT']);
SELECT table_privs_are('robotelos_participation_store', 'robotelos_participation_operator', ARRAY['SELECT']);
SELECT is_empty(
  $$ SELECT 1 WHERE has_any_column_privilege('robotelos_participation_operator', 'robotelos_participation_calls', 'INSERT, UPDATE')
        OR has_any_column_privilege('robotelos_participation_operator', 'robotelos_participations', 'INSERT')
        OR has_table_privilege('robotelos_participation_operator', 'robotelos_participation_calls', 'DELETE')
        OR has_table_privilege('robotelos_participation_operator', 'robotelos_participations', 'DELETE') $$,
  'the operator creates and deletes no call and no activation, and changes no call');
SELECT is_empty(
  $$ SELECT relname FROM pg_class WHERE oid = 'robotelos_participation_write_offs'::regclass AND NOT (relrowsecurity AND relforcerowsecurity) $$,
  'row level security is enabled and forced on the records');
SELECT policies_are('robotelos_participation_write_offs', ARRAY['operator_read', 'operator_record']);
SELECT policy_roles_are('robotelos_participation_write_offs', 'operator_read', ARRAY['robotelos_participation_operator']);
SELECT policy_roles_are('robotelos_participation_write_offs', 'operator_record', ARRAY['robotelos_participation_operator']);
SELECT policy_roles_are('robotelos_participations', 'operator_read', ARRAY['robotelos_participation_operator']);
SELECT policy_roles_are('robotelos_participations', 'operator_write_off', ARRAY['robotelos_participation_operator']);
SELECT policy_roles_are('robotelos_participation_calls', 'operator_read', ARRAY['robotelos_participation_operator']);
SELECT policy_cmd_is('robotelos_participation_write_offs', 'operator_read', 'SELECT');
SELECT policy_cmd_is('robotelos_participation_write_offs', 'operator_record', 'INSERT');
SELECT policy_cmd_is('robotelos_participations', 'operator_read', 'SELECT');
SELECT policy_cmd_is('robotelos_participations', 'operator_write_off', 'UPDATE');
SELECT policy_cmd_is('robotelos_participation_calls', 'operator_read', 'SELECT');
-- pg_temp comes last in both trigger functions: a temporary table of the caller must not stand in for the records or the activations.
SELECT is((SELECT proconfig FROM pg_proc WHERE proname = 'robotelos_participation_write_offs_apply' AND pronamespace = current_schema()::regnamespace),
  ARRAY['search_path=' || current_schema() || ', pg_temp'], 'the function of the record has a fixed search path, with pg_temp last');
SELECT is((SELECT proconfig FROM pg_proc WHERE proname = 'robotelos_participations_written_off_check' AND pronamespace = current_schema()::regnamespace),
  ARRAY['search_path=' || current_schema() || ', pg_temp'], 'the function that checks the record has a fixed search path, with pg_temp last');
SELECT has_trigger('robotelos_participation_write_offs', 'robotelos_participation_write_offs_apply');
SELECT has_trigger('robotelos_participations', 'robotelos_participations_written_off_check');

-- The activations that the tests below write off, or refuse to.
SET LOCAL ROLE robotelos_participation;
SELECT set_config('robotelos.account_id', 'a', true);
SELECT t_open('wo1');
SELECT t_to('wo1', 'closing');
SELECT t_open('wo2');
SELECT t_active('wo3');
SELECT t_open('wo4');
SELECT t_to('wo4', 'ended');
SELECT t_open('wo6');
SELECT t_to('wo6', 'closing');
SELECT t_open('wo7');
SELECT t_begin('wo7', 'create');
SELECT t_to('wo7', 'closing');
SELECT t_open('chk');
SELECT t_to('chk', 'closing');
SELECT t_open('att1');
SELECT t_to('att1', 'closing');
SELECT t_open('att2');
SELECT t_to('att2', 'closing');
SELECT set_config('robotelos.account_id', 'b', true);
SELECT t_open('wob');
SELECT t_to('wob', 'closing');
SELECT set_config('robotelos.account_id', 'a', true);

SET LOCAL ROLE robotelos_participation_operator;
SELECT set_config('robotelos.account_id', '', true);
SELECT isnt_empty($$ SELECT 1 FROM robotelos_participations WHERE account_id = 'b' $$, 'the operator sees the activations of every account');
SELECT isnt_empty($$ SELECT 1 FROM robotelos_participation_calls WHERE account_id = 'b' $$, 'the operator sees the calls of every account');
SELECT is_empty($$ SELECT 1 FROM robotelos_participations WHERE state = 'ended' $$, 'the operator does not see an ended activation');
SELECT throws_ok($$ SELECT principal FROM robotelos_participations $$, '42501',
  'permission denied for table robotelos_participations', 'the operator does not read who asked');
SELECT throws_ok($$ INSERT INTO robotelos_participations (account_id) VALUES ('a') $$, '42501',
  'permission denied for table robotelos_participations', 'the operator creates no activation');
SELECT throws_ok($$ DELETE FROM robotelos_participations $$, '42501',
  'permission denied for table robotelos_participations', 'the operator deletes no activation');
SELECT throws_ok($$ SELECT t_set('wo6', 'checks = 1') $$, '42501',
  'permission denied for table robotelos_participations', 'the operator changes no other column of an activation');
SELECT throws_ok($$ SELECT t_to('wo3', 'written_off') $$, 'P0001', 'the update of activation wo3 reached 0 rows',
  'the operator does not even see an active activation as one to change');
SELECT throws_ok($$ SELECT t_to('wo6', 'written_off') $$, '23514', 'a write-off needs its record',
  'a direct update of the state writes nothing off, also for the operator');
SELECT results_eq($$ SELECT state FROM robotelos_participations WHERE call_id = 'call-0000000000-wo6' $$, $$ VALUES ('closing') $$,
  'the activation is still closing');

SELECT throws_ok($$ SELECT t_record('wo2') $$, '23514', 'only a closing activation is written off', 'a reserved activation is not written off');
SELECT throws_ok($$ SELECT t_record('wo3') $$, '23514', 'only a closing activation is written off', 'an active activation is not written off');
SELECT throws_ok($$ SELECT t_record('wo4') $$, '23514', 'only a closing activation is written off', 'an ended activation is not written off');
SELECT throws_ok($$ SELECT t_record('nothing') $$, '23503',
  'insert or update on table "robotelos_participation_write_offs" violates foreign key constraint "robotelos_participation_write_offs_activation"',
  'an activation that does not exist is not written off');
SELECT is_empty($$ SELECT 1 FROM robotelos_participation_write_offs WHERE call_id IN
  ('call-0000000000-wo2', 'call-0000000000-wo3', 'call-0000000000-wo4', 'call-0000000000-nothing') $$, 'a refused write-off leaves no record');
SELECT throws_ok($$ SELECT t_record('wo7') $$, '23514', 'an activation is written off only after settle_after',
  'a create that can still arrive is not written off');
SELECT is_empty($$ SELECT 1 FROM robotelos_participation_write_offs WHERE call_id = 'call-0000000000-wo7' $$, 'that refusal leaves no record');
SELECT results_eq($$ SELECT state FROM robotelos_participations WHERE call_id = 'call-0000000000-wo7' $$, $$ VALUES ('closing') $$,
  'and the activation is still closing');

SELECT throws_ok(format('SELECT t_record(''chk'', %L, %L)', who, why), '23514',
  t_check('robotelos_participation_write_offs', 'robotelos_participation_write_offs_' || col || '_check'), what)
  FROM (VALUES ('', 'r', 'operator_name', 'a name is not empty'), ('   ', 'r', 'operator_name', 'a name is not blank'),
               (' Jane', 'r', 'operator_name', 'a name has no leading space'), ('Jane ', 'r', 'operator_name', 'a name has no trailing space'),
               ('Jane' || chr(10), 'r', 'operator_name', 'a name has no control character'),
               (repeat('x', 201), 'r', 'operator_name', 'a name has at most 200 characters'),
               ('Jane', '', 'reason', 'a reason is not empty'), ('Jane', ' r', 'reason', 'a reason has no leading space'), ('Jane', 'r' || chr(9), 'reason', 'a reason has no control character'),
               ('Jane', repeat('y', 1001), 'reason', 'a reason has at most 1000 characters')) v(who, why, col, what);
SELECT throws_ok($$ INSERT INTO robotelos_participation_write_offs (account_id, call_id, generation, activation_id, operator_name, reason, login)
     VALUES ('a', 'call-0000000000-chk', 1, 'one', 'Jane Operator', 'r', 'somebody-else') $$, '42501',
  'permission denied for table robotelos_participation_write_offs', 'the login of a record cannot be given');
SELECT throws_ok($$ INSERT INTO robotelos_participation_write_offs (account_id, call_id, generation, activation_id, operator_name, reason, written_off_at)
     VALUES ('a', 'call-0000000000-chk', 1, 'one', 'Jane Operator', 'r', now()) $$, '42501',
  'permission denied for table robotelos_participation_write_offs', 'the time of a record cannot be given');

SELECT lives_ok($$ SELECT t_record('wo1') $$, 'the operator writes a closing activation off with one record');
SELECT results_eq($$ SELECT state FROM robotelos_participations WHERE call_id = 'call-0000000000-wo1' $$, $$ VALUES ('written_off') $$,
  'the record wrote the activation off in the same step');
SELECT results_eq($$ SELECT operator_name, reason, login = session_user, written_off_at > clock_timestamp() - interval '1 minute'
                                AND written_off_at <= clock_timestamp()
                       FROM robotelos_participation_write_offs WHERE call_id = 'call-0000000000-wo1' $$,
  $$ VALUES ('Jane Operator', 'the media server is gone for good', true, true) $$, 'the record holds the name, the reason, the login and the time');
SELECT throws_ok($$ SELECT t_record('wo1') $$, '23505',
  'duplicate key value violates unique constraint "robotelos_participation_write_offs_pkey"', 'an activation has one record');
SELECT throws_ok($$ UPDATE robotelos_participation_write_offs SET reason = 'other' $$, '42501',
  'permission denied for table robotelos_participation_write_offs', 'a record is not changed');
SELECT throws_ok($$ DELETE FROM robotelos_participation_write_offs $$, '42501',
  'permission denied for table robotelos_participation_write_offs', 'a record is not deleted');
SELECT lives_ok($$ SELECT t_record('wob', account => 'b') $$, 'the operator writes off an activation of another account');
SELECT lives_ok($$ SELECT t_record('chk', repeat('x', 200), repeat('y', 1000)) $$, 'a name of 200 and a reason of 1000 characters');

-- After a write-off the controller changes nothing, and nobody but the operator reads or writes a record.
SET LOCAL ROLE robotelos_participation;
SELECT set_config('robotelos.account_id', 'a', true);
SELECT throws_ok($$ SELECT t_set('wo1', 'checks = 1') $$, '42501',
  'new row violates row-level security policy "written_off_by_operator" for table "robotelos_participations"',
  'the controller still changes nothing in a written-off activation');
SELECT throws_ok($$ SELECT t_join('wo1', 'second') $$, '23505',
  'duplicate key value violates unique constraint "robotelos_participations_one_open"', 'a new assistant in the call is still refused');
SELECT throws_ok($$ SELECT 1 FROM robotelos_participation_write_offs $$, '42501',
  'permission denied for table robotelos_participation_write_offs', 'the controller does not read a record');
SELECT throws_ok($$ SELECT t_record('att1') $$, '42501',
  'permission denied for table robotelos_participation_write_offs', 'the controller writes no record');
SET LOCAL ROLE robotelos_participation_sweeper;
SELECT throws_ok($$ SELECT 1 FROM robotelos_participation_write_offs $$, '42501',
  'permission denied for table robotelos_participation_write_offs', 'the sweeper does not read a record');
SELECT throws_ok($$ SELECT t_record('att1') $$, '42501',
  'permission denied for table robotelos_participation_write_offs', 'the sweeper writes no record');

-- A temporary table with the name of a table of ours must not stand in for it, as a plain role of the operator. First for the
-- records: the check of the state looks for the record of its own, not for a forged one.
SET LOCAL ROLE robotelos_participation_operator;
CREATE TEMPORARY TABLE robotelos_participation_write_offs (account_id text, call_id text, generation bigint, activation_id text,
    operator_name text, reason text, login text, written_off_at timestamptz);
INSERT INTO pg_temp.robotelos_participation_write_offs VALUES ('a', 'call-0000000000-att1', 1, 'one', 'Mallory', 'forged', 'mallory', now());
DISCARD PLANS;
SELECT throws_ok($$ SELECT t_to('att1', 'written_off') $$, '23514', 'a write-off needs its record',
  'a temporary table does not stand in for the record');
DROP TABLE pg_temp.robotelos_participation_write_offs;
SELECT results_eq($$ SELECT state FROM robotelos_participations WHERE call_id = 'call-0000000000-att1' $$, $$ VALUES ('closing') $$,
  'and the activation is still closing');
-- Then for the activations: the record writes the real activation off and touches no table of the caller.
CREATE TEMPORARY TABLE robotelos_participations AS
    SELECT account_id, call_id, generation, activation_id, state FROM robotelos_participations WHERE call_id = 'call-0000000000-att2';
DISCARD PLANS;
SELECT lives_ok($$ SELECT t_record('att2') $$, 'a record is written beside a temporary table of the activations');
SELECT results_eq($$ SELECT state FROM pg_temp.robotelos_participations $$, $$ VALUES ('closing') $$,
  'the temporary table of the activations is not written');
DROP TABLE pg_temp.robotelos_participations;
SELECT results_eq($$ SELECT state FROM robotelos_participations WHERE call_id = 'call-0000000000-att2' $$, $$ VALUES ('written_off') $$,
  'the real activation is written off');
RESET ROLE;

-- Since when an activation is closing ------------------------------------------------------------------------------------------------
-- closing_at is set by a trigger of the database, once, when the state becomes "closing". Nobody can give it, and no later change moves it.

CREATE FUNCTION t_closing(name text) RETURNS timestamptz LANGUAGE sql AS $$
    SELECT closing_at FROM robotelos_participations WHERE call_id = 'call-0000000000-' || name;
$$;

-- A new activation that carries a time in closing_at, as a forged request would.
CREATE FUNCTION t_join_forged(name text) RETURNS void LANGUAGE sql AS $$
    INSERT INTO robotelos_participations (account_id, call_id, generation, activation_id, request_digest, principal, agent_id, audience,
                                          grant_id, consent_revision, permission_until, provider, resource_id, owner_epoch, closing_at)
    VALUES (current_setting('robotelos.account_id'), 'call-0000000000-' || name, 1, 'one', 'digest', 'person', 'agent', 'both',
            'grant', 1, clock_timestamp() + interval '10 seconds', 'asterisk', 'rbt-forged-' || name, t_epoch(name), now() - interval '1 day');
$$;

SELECT has_trigger('robotelos_participations', 'robotelos_participations_closing_since');
SELECT is((SELECT proconfig FROM pg_proc WHERE proname = 'robotelos_participations_closing_since' AND pronamespace = current_schema()::regnamespace),
  ARRAY['search_path=' || current_schema() || ', pg_temp'], 'the function that sets closing_at has a fixed search path, with pg_temp last');
SELECT is((SELECT tgtype::int FROM pg_trigger WHERE tgname = 'robotelos_participations_closing_since' AND tgrelid = 'robotelos_participations'::regclass),
  23, 'the trigger runs before each insert or update of a row');

SET LOCAL ROLE robotelos_participation;
SELECT set_config('robotelos.account_id', 'a', true);
SELECT t_open('cs1');
SELECT is(t_closing('cs1'), NULL, 'a reserved activation is not closing');
SELECT t_call('cs2');
SELECT t_join_forged('cs2');
SELECT is(t_closing('cs2'), NULL, 'a time given at insert is ignored');
SELECT t_active('cs3');
SELECT is(t_closing('cs3'), NULL, 'an active activation is not closing');

SELECT set_config('robotelos_test.t0', clock_timestamp()::text, false);
SELECT pg_sleep(0.01);
SELECT t_to('cs1', 'closing');
SELECT ok(t_closing('cs1') > now() AND t_closing('cs1') >= current_setting('robotelos_test.t0')::timestamptz AND t_closing('cs1') <= clock_timestamp(),
  'the time is that of the change to closing, on the clock of the database');
SELECT t_to('cs3', 'closing');
SELECT ok(t_closing('cs3') > now() AND t_closing('cs3') >= current_setting('robotelos_test.t0')::timestamptz AND t_closing('cs3') <= clock_timestamp(),
  'an active activation that begins to close gets the time too');
SELECT set_config('robotelos_test.c1', t_closing('cs1')::text, false);
SELECT set_config('robotelos_test.c3', t_closing('cs3')::text, false);

SELECT pg_sleep(0.01);
SELECT t_set('cs1', 'state = ''closing''');
SELECT is(t_closing('cs1'), current_setting('robotelos_test.c1')::timestamptz, 'closing again keeps the time');
SELECT t_set('cs1', 'checks = checks + 1, next_check = clock_timestamp() + interval ''1 hour''');
SELECT is(t_closing('cs1'), current_setting('robotelos_test.c1')::timestamptz, 'a postponed check keeps the time');
SELECT throws_ok($$ SELECT t_set('cs1', 'closing_at = now()') $$, '42501', 'permission denied for table robotelos_participations',
  'the controller cannot change the time');

RESET ROLE;
UPDATE robotelos_participations SET closing_at = '2001-01-01 00:00:00+00' WHERE call_id = 'call-0000000000-cs1';
SELECT is(t_closing('cs1'), current_setting('robotelos_test.c1')::timestamptz, 'a time given at update is ignored, also for a superuser');
UPDATE robotelos_participations SET closing_at = NULL WHERE call_id = 'call-0000000000-cs1';
SELECT is(t_closing('cs1'), current_setting('robotelos_test.c1')::timestamptz, 'the time cannot be emptied');

SET LOCAL ROLE robotelos_participation_sweeper;
SELECT set_config('robotelos.account_id', '', true);
SELECT is(t_closing('cs1'), current_setting('robotelos_test.c1')::timestamptz, 'the sweeper reads the time');
SELECT throws_ok($$ SELECT updated_at FROM robotelos_participations $$, '42501', 'permission denied for table robotelos_participations',
  'the sweeper still cannot read updated_at');
SELECT throws_ok($$ UPDATE robotelos_participations SET closing_at = now() $$, '42501', 'permission denied for table robotelos_participations',
  'the sweeper cannot change the time');

SET LOCAL ROLE robotelos_participation_operator;
SELECT set_config('robotelos.account_id', '', true);
SELECT is(t_closing('cs1'), current_setting('robotelos_test.c1')::timestamptz, 'the operator reads the time');
SELECT throws_ok($$ UPDATE robotelos_participations SET closing_at = now() $$, '42501', 'permission denied for table robotelos_participations',
  'the operator cannot change the time');
SELECT lives_ok($$ SELECT t_record('cs1') $$, 'the operator writes the activation off');
SELECT is(t_closing('cs1'), current_setting('robotelos_test.c1')::timestamptz, 'a write-off keeps the time');

SET LOCAL ROLE robotelos_participation;
SELECT set_config('robotelos.account_id', 'a', true);
SELECT t_settled('cs3');
SELECT t_finish('cs3', 'absent');
SELECT t_to('cs3', 'ended');
SELECT is(t_closing('cs3'), current_setting('robotelos_test.c3')::timestamptz, 'the end of the activation keeps the time');
RESET ROLE;

SELECT * FROM finish();

ROLLBACK;
