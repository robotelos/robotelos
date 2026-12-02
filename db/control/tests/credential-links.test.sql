-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- pgTAP: one-time links to the credential intake (migration 20261118330000).
--
--   * a link holds a hash and a reference, never a token or a value, and the table has forced row level security,
--   * only a member who may manage models creates a link, for their own account, in their own name,
--   * an account sees its own links and no other account's,
--   * the holder of a token sees exactly that link without any account, and can spend it once,
--   * nothing but used_at can be changed, and a spent link cannot be spent again.

BEGIN;

SELECT plan(20);

SELECT has_table('credential_links');
SELECT hasnt_column('credential_links', 'token', 'the token itself is never stored');
SELECT col_type_is('credential_links', 'token_hash', 'bytea', 'only the hash of the token is stored');
SELECT is_empty(
  $$ SELECT c.relname FROM pg_class c
      WHERE c.relnamespace = current_schema()::regnamespace AND c.relname = 'credential_links'
        AND NOT (c.relrowsecurity AND c.relforcerowsecurity) $$,
  'row level security is enabled and forced'
);
SELECT policies_are('credential_links', ARRAY['credential_links_select', 'credential_links_insert', 'credential_links_spend']);

INSERT INTO robotelos_users (user_id, email) VALUES
  ('00000000-0000-0000-0000-0000000000a1', 'owner1@example.test'),
  ('00000000-0000-0000-0000-0000000000a2', 'owner2@example.test'),
  ('00000000-0000-0000-0000-0000000000a3', 'reporter1@example.test');
INSERT INTO accounts (id, primary_owner_user_id, name, slug) VALUES
  ('00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-0000000000a1', 'One', 'one'),
  ('00000000-0000-0000-0000-0000000000b2', '00000000-0000-0000-0000-0000000000a2', 'Two', 'two');
INSERT INTO accounts_memberships (user_id, account_id, account_role) VALUES
  ('00000000-0000-0000-0000-0000000000a1', '00000000-0000-0000-0000-0000000000b1', 'owner'),
  ('00000000-0000-0000-0000-0000000000a3', '00000000-0000-0000-0000-0000000000b1', 'reporter'),
  ('00000000-0000-0000-0000-0000000000a2', '00000000-0000-0000-0000-0000000000b2', 'owner');

SELECT throws_ok(
  $$ INSERT INTO credential_links (account_id, secret_ref, token_hash, expires_at)
     VALUES ('00000000-0000-0000-0000-0000000000b1', 'sk-live-0123456789', decode(repeat('ab', 32), 'hex'), now() + interval '10 minutes') $$,
  '23514', NULL, 'a value is refused where a reference belongs');
SELECT throws_ok(
  $$ INSERT INTO credential_links (account_id, secret_ref, token_hash, expires_at)
     VALUES ('00000000-0000-0000-0000-0000000000b1', 'secret://models/x', decode('abcd', 'hex'), now() + interval '10 minutes') $$,
  '23514', NULL, 'a hash is 32 bytes');
SELECT throws_ok(
  $$ INSERT INTO credential_links (account_id, secret_ref, token_hash, expires_at)
     VALUES ('00000000-0000-0000-0000-0000000000b1', 'secret://models/x', decode(repeat('ab', 32), 'hex'), now() - interval '1 minute') $$,
  '23514', NULL, 'a link cannot expire before it exists');

DO $$
DECLARE
    r record;
BEGIN
    FOR r IN SELECT c.relname, c.relkind FROM pg_class c
              WHERE c.relnamespace = pg_my_temp_schema() AND c.relkind IN ('r', 'S')
    LOOP
        EXECUTE format('GRANT ALL ON %s %I TO robotelos_app',
                       CASE r.relkind WHEN 'S' THEN 'SEQUENCE' ELSE 'TABLE' END, r.relname);
    END LOOP;
END
$$;

SET LOCAL ROLE robotelos_app;

SELECT set_config('robotelos.account_id', '00000000-0000-0000-0000-0000000000b1', true);
SELECT set_config('robotelos.user_id', '00000000-0000-0000-0000-0000000000a1', true);
SELECT lives_ok(
  $$ INSERT INTO credential_links (id, account_id, secret_ref, token_hash, created_by, expires_at)
     VALUES ('00000000-0000-0000-0000-0000000000c1', '00000000-0000-0000-0000-0000000000b1', 'secret://models/m1',
             decode(repeat('ab', 32), 'hex'), '00000000-0000-0000-0000-0000000000a1', now() + interval '10 minutes') $$,
  'an owner creates a link for the own account');
SELECT throws_ok(
  $$ INSERT INTO credential_links (account_id, secret_ref, token_hash, created_by, expires_at)
     VALUES ('00000000-0000-0000-0000-0000000000b2', 'secret://models/m2', decode(repeat('cd', 32), 'hex'),
             '00000000-0000-0000-0000-0000000000a1', now() + interval '10 minutes') $$,
  '42501', NULL, 'a link cannot be created for another account');
SELECT throws_ok(
  $$ INSERT INTO credential_links (account_id, secret_ref, token_hash, created_by, expires_at)
     VALUES ('00000000-0000-0000-0000-0000000000b1', 'secret://models/m2', decode(repeat('ef', 32), 'hex'),
             '00000000-0000-0000-0000-0000000000a3', now() + interval '10 minutes') $$,
  '42501', NULL, 'a link cannot be created in another member''s name');
SELECT is((SELECT count(*)::int FROM credential_links), 1, 'the account sees its link');

SELECT set_config('robotelos.user_id', '00000000-0000-0000-0000-0000000000a3', true);
SELECT throws_ok(
  $$ INSERT INTO credential_links (account_id, secret_ref, token_hash, created_by, expires_at)
     VALUES ('00000000-0000-0000-0000-0000000000b1', 'secret://models/m2', decode(repeat('12', 32), 'hex'),
             '00000000-0000-0000-0000-0000000000a3', now() + interval '10 minutes') $$,
  '42501', NULL, 'a reporter, who may not manage models, cannot create a link');

-- Another account sees nothing; nor does a transaction with no account and no token.
SELECT set_config('robotelos.account_id', '00000000-0000-0000-0000-0000000000b2', true);
SELECT set_config('robotelos.user_id', '00000000-0000-0000-0000-0000000000a2', true);
SELECT is((SELECT count(*)::int FROM credential_links), 0, 'another account sees none of the links');
SELECT set_config('robotelos.account_id', '', true);
SELECT is((SELECT count(*)::int FROM credential_links), 0, 'with no account and no token nothing is visible');

-- The person who opens the link has no account in the transaction, only the token.
SELECT set_config('robotelos.link_token_hash', repeat('ab', 32), true);
SELECT is((SELECT count(*)::int FROM credential_links), 1, 'the holder of the token sees that link');
SELECT throws_ok($$ UPDATE credential_links SET secret_ref = 'secret://models/other' $$,
  '42501', NULL, 'nothing but used_at can be changed');
SELECT isnt_empty($$ UPDATE credential_links SET used_at = now() RETURNING 1 $$, 'the holder spends the link');
SELECT is_empty($$ UPDATE credential_links SET used_at = now() RETURNING 1 $$, 'a spent link cannot be spent again');
SELECT set_config('robotelos.link_token_hash', repeat('00', 32), true);
SELECT is((SELECT count(*)::int FROM credential_links), 0, 'another token opens nothing');

SELECT * FROM finish();
ROLLBACK;
