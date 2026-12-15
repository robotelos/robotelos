-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- pgTAP: the control plane resource model (migration 20261117100001):
-- environments, dependencies, agents, drafts and immutable versions, releases,
-- active versions, deployments, promotions, fleets, runtime pools, outbox, audit.

BEGIN;

SELECT plan(149);

-- Structure ------------------------------------------------------------------

SELECT has_table(t) FROM unnest(ARRAY[
  'environments', 'ai_models', 'ai_model_versions', 'prompts', 'prompt_versions',
  'skills', 'skill_versions', 'mcp_tools', 'mcp_tool_versions',
  'agents', 'agent_versions', 'agent_version_prompts', 'agent_version_skills',
  'agent_version_tools', 'agent_version_agents', 'agent_releases',
  'agent_rollouts', 'agent_rollout_revisions', 'promotion_requests', 'promotion_approvals',
  'evaluation_results', 'fleets', 'fleet_registrations', 'fleet_account_grants',
  'fleet_revisions', 'agent_rollout_observations', 'runtime_pool_intents',
  'runtime_pool_status', 'outbox_events', 'audit_events'
]) AS t;

SELECT is_empty(
  $$ SELECT c.relname FROM pg_class c
      JOIN pg_attribute a ON a.attrelid = c.oid AND a.attname = 'account_id' AND NOT a.attisdropped
     WHERE c.relnamespace = current_schema()::regnamespace AND c.relkind = 'r'
       AND c.relname IN (
         'environments', 'ai_models', 'ai_model_versions', 'prompts', 'prompt_versions',
         'skills', 'skill_versions', 'mcp_tools', 'mcp_tool_versions',
         'agents', 'agent_versions', 'agent_version_prompts', 'agent_version_skills',
         'agent_version_tools', 'agent_version_agents', 'agent_releases',
         'agent_rollouts', 'agent_rollout_revisions', 'promotion_requests', 'promotion_approvals',
         'evaluation_results', 'fleet_account_grants', 'agent_rollout_observations',
         'outbox_events', 'audit_events')
       AND NOT (c.relrowsecurity AND c.relforcerowsecurity) $$,
  'row level security is enabled and forced on every account-scoped control plane table'
);

SELECT col_is_unique('agents', ARRAY['account_id', 'name'], 'an agent name is unique within an account');
SELECT col_is_unique('agent_rollouts', ARRAY['account_id', 'agent_id', 'environment_id'],
  'one active version per agent and environment');
SELECT has_index('agent_versions', 'agent_versions_one_working_draft_per_agent', 'an agent has at most one working draft');

-- Fixtures: two accounts, each with the seeded environments -------------------

INSERT INTO robotelos_users (user_id, email) VALUES
  ('00000000-0000-0000-0000-0000000000a1', 'a1@example.test'),
  ('00000000-0000-0000-0000-0000000000a2', 'a2@example.test');
INSERT INTO accounts (id, primary_owner_user_id, name, slug) VALUES
  ('00000000-0000-0000-0000-00000000aaa1', '00000000-0000-0000-0000-0000000000a1', 'A1', 'a1'),
  ('00000000-0000-0000-0000-00000000aaa2', '00000000-0000-0000-0000-0000000000a2', 'A2', 'a2');

SELECT results_eq(
  $$ SELECT environment_name, enabled FROM environments
      WHERE account_id = '00000000-0000-0000-0000-00000000aaa1' ORDER BY sort_order $$,
  $$ VALUES ('dev'::text, true), ('stg', false), ('prod', true) $$,
  'a new account gets the fixed catalog: dev and prod enabled, stg disabled (ADR-0060)'
);
SELECT throws_ok(
  $$ INSERT INTO environments (account_id, environment_name, type, label)
     VALUES ('00000000-0000-0000-0000-00000000aaa1', 'prod', 'sandbox', 'Prod') $$,
  '23514', NULL, 'an environment name and its type must agree'
);
SELECT throws_ok(
  $$ INSERT INTO environments (account_id, environment_name, type, label)
     VALUES ('00000000-0000-0000-0000-00000000aaa1', 'beta', 'live', 'Beta') $$,
  '23514', NULL, 'there is no beta environment'
);

-- Dependencies for both accounts.
INSERT INTO ai_models (id, account_id, name) VALUES
  ('10000000-0000-0000-0000-0000000000a1', '00000000-0000-0000-0000-00000000aaa1', 'm'),
  ('10000000-0000-0000-0000-0000000000a2', '00000000-0000-0000-0000-00000000aaa2', 'm');
INSERT INTO ai_model_versions (id, ai_model_id, account_id, version, provider, provider_model_id, auth_strategy) VALUES
  ('11000000-0000-0000-0000-0000000000a1', '10000000-0000-0000-0000-0000000000a1', '00000000-0000-0000-0000-00000000aaa1', 1, 'openai', 'fake-1', 'api_key'),
  ('11000000-0000-0000-0000-0000000000a2', '10000000-0000-0000-0000-0000000000a2', '00000000-0000-0000-0000-00000000aaa2', 1, 'openai', 'fake-1', 'api_key');
INSERT INTO prompts (id, account_id, name) VALUES
  ('20000000-0000-0000-0000-0000000000a1', '00000000-0000-0000-0000-00000000aaa1', 'p');
INSERT INTO prompt_versions (id, prompt_id, account_id, version, content) VALUES
  ('21000000-0000-0000-0000-0000000000a1', '20000000-0000-0000-0000-0000000000a1', '00000000-0000-0000-0000-00000000aaa1', 1, 'You are helpful.');
INSERT INTO skills (id, account_id, name) VALUES
  ('30000000-0000-0000-0000-0000000000a1', '00000000-0000-0000-0000-00000000aaa1', 's');
INSERT INTO skill_versions (id, skill_id, account_id, version, content) VALUES
  ('31000000-0000-0000-0000-0000000000a1', '30000000-0000-0000-0000-0000000000a1', '00000000-0000-0000-0000-00000000aaa1', 1, 'skill body');

-- Agents, drafts and versions ------------------------------------------------

INSERT INTO agents (id, account_id, name) VALUES
  ('40000000-0000-0000-0000-0000000000a1', '00000000-0000-0000-0000-00000000aaa1', 'support');
INSERT INTO agent_versions (id, agent_id, account_id, ai_model_version_id, prompt_version_id, version, is_working_draft, status)
VALUES ('41000000-0000-0000-0000-0000000000d1', '40000000-0000-0000-0000-0000000000a1',
        '00000000-0000-0000-0000-00000000aaa1', '11000000-0000-0000-0000-0000000000a1',
        '21000000-0000-0000-0000-0000000000a1', 0, true, 'draft');

SELECT throws_ok(
  $$ INSERT INTO agent_versions (agent_id, account_id, ai_model_version_id, version, is_working_draft, status)
     VALUES ('40000000-0000-0000-0000-0000000000a1', '00000000-0000-0000-0000-00000000aaa1',
             '11000000-0000-0000-0000-0000000000a1', 0, true, 'draft') $$,
  '23505', NULL, 'a second working draft for the same agent is refused'
);
SELECT throws_ok(
  $$ INSERT INTO agent_versions (agent_id, account_id, ai_model_version_id, version, is_working_draft, status)
     VALUES ('40000000-0000-0000-0000-0000000000a1', '00000000-0000-0000-0000-00000000aaa1',
             '11000000-0000-0000-0000-0000000000a2', 1, false, 'published') $$,
  '23503', NULL, 'a version cannot use another account''s model version'
);
SELECT throws_ok(
  $$ INSERT INTO agent_versions (agent_id, account_id, ai_model_version_id, version, is_working_draft, status)
     VALUES ('40000000-0000-0000-0000-0000000000a1', '00000000-0000-0000-0000-00000000aaa2',
             '11000000-0000-0000-0000-0000000000a2', 1, false, 'published') $$,
  '23503', NULL, 'a version cannot claim an agent of another account'
);
SELECT throws_ok(
  $$ INSERT INTO agent_versions (agent_id, account_id, ai_model_version_id, version, is_working_draft, status)
     VALUES ('40000000-0000-0000-0000-0000000000a1', '00000000-0000-0000-0000-00000000aaa1',
             '11000000-0000-0000-0000-0000000000a1', 0, false, 'published') $$,
  '23514', NULL, 'a published version has a positive number and a draft has number 0'
);

-- Draft revision counting: the draft and every link to it count.
SELECT is((SELECT draft_revision FROM agent_versions WHERE id = '41000000-0000-0000-0000-0000000000d1'), 0::bigint,
  'a new draft starts at revision 0');
UPDATE agent_versions SET temperature = 0.2 WHERE id = '41000000-0000-0000-0000-0000000000d1';
SELECT is((SELECT draft_revision FROM agent_versions WHERE id = '41000000-0000-0000-0000-0000000000d1'), 1::bigint,
  'editing the draft counts one revision');
INSERT INTO agent_version_skills (agent_version_id, skill_version_id, account_id)
VALUES ('41000000-0000-0000-0000-0000000000d1', '31000000-0000-0000-0000-0000000000a1', '00000000-0000-0000-0000-00000000aaa1');
SELECT is((SELECT draft_revision FROM agent_versions WHERE id = '41000000-0000-0000-0000-0000000000d1'), 2::bigint,
  'linking a skill counts as a change to the draft');

-- A published version: create it, then prove it is immutable.
INSERT INTO agent_versions (id, agent_id, account_id, ai_model_version_id, prompt_version_id, version, is_working_draft, status)
VALUES ('41000000-0000-0000-0000-0000000000b1', '40000000-0000-0000-0000-0000000000a1',
        '00000000-0000-0000-0000-00000000aaa1', '11000000-0000-0000-0000-0000000000a1',
        '21000000-0000-0000-0000-0000000000a1', 1, false, 'published');
-- A version is sealed by its release.
INSERT INTO agent_releases (id, account_id, agent_id, agent_version_id, version, digest, schema_version, artifact)
VALUES ('50000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-00000000aaa1',
        '40000000-0000-0000-0000-0000000000a1', '41000000-0000-0000-0000-0000000000b1', 1,
        'sha256:' || repeat('a', 64), 1, '{"kind":"AgentRelease"}');

-- Releases are immutable and one per version.
SELECT throws_ok(
  $$ UPDATE agent_versions SET temperature = 0.9 WHERE id = '41000000-0000-0000-0000-0000000000b1' $$,
  '55000', NULL, 'a published version cannot be edited'
);
SELECT throws_ok(
  $$ DELETE FROM agent_versions WHERE id = '41000000-0000-0000-0000-0000000000b1' $$,
  '55000', NULL, 'a published version cannot be deleted'
);
SELECT throws_ok(
  $$ INSERT INTO agent_version_skills (agent_version_id, skill_version_id, account_id)
     VALUES ('41000000-0000-0000-0000-0000000000b1', '31000000-0000-0000-0000-0000000000a1', '00000000-0000-0000-0000-00000000aaa1') $$,
  '55000', NULL, 'a published version''s dependencies cannot change'
);
SELECT lives_ok(
  $$ UPDATE agent_versions SET status = 'retired' WHERE id = '41000000-0000-0000-0000-0000000000b1';
     UPDATE agent_versions SET status = 'published' WHERE id = '41000000-0000-0000-0000-0000000000b1' $$,
  'a published version can be retired and brought back: status is its only mutable field'
);

SELECT throws_ok(
  $$ UPDATE agent_releases SET artifact = '{"kind":"changed"}' WHERE id = '50000000-0000-0000-0000-0000000000b1' $$,
  '55000', NULL, 'a release artifact cannot be updated'
);
SELECT throws_ok(
  $$ DELETE FROM agent_releases WHERE id = '50000000-0000-0000-0000-0000000000b1' $$,
  '55000', NULL, 'a release cannot be deleted'
);
SELECT throws_ok(
  $$ INSERT INTO agent_releases (account_id, agent_id, agent_version_id, version, digest, schema_version, artifact)
     VALUES ('00000000-0000-0000-0000-00000000aaa1', '40000000-0000-0000-0000-0000000000a1',
             '41000000-0000-0000-0000-0000000000b1', 2, 'sha256:' || repeat('b', 64), 1, '{}') $$,
  '23505', NULL, 'a version has exactly one release'
);
SELECT throws_ok(
  $$ INSERT INTO agent_releases (account_id, agent_id, agent_version_id, version, digest, schema_version, artifact)
     VALUES ('00000000-0000-0000-0000-00000000aaa1', '40000000-0000-0000-0000-0000000000a1',
             '41000000-0000-0000-0000-0000000000d1', 3, 'sha256:' || repeat('c', 64), 1, '{}') $$,
  '55000', NULL, 'a working draft cannot be released'
);
SELECT throws_ok(
  $$ INSERT INTO agent_releases (account_id, agent_id, agent_version_id, version, digest, schema_version, artifact)
     VALUES ('00000000-0000-0000-0000-00000000aaa1', '40000000-0000-0000-0000-0000000000a1',
             '41000000-0000-0000-0000-0000000000b1', 4, 'md5:zzz', 1, '{}') $$,
  '23514', NULL, 'a digest must be sha256:<64 hex>'
);


-- A version row alone can never be committed: it needs its release (checked at commit).
SET CONSTRAINTS agent_versions_requires_release IMMEDIATE;
SELECT throws_ok(
  $$ INSERT INTO agent_versions (agent_id, account_id, ai_model_version_id, version, is_working_draft, status)
     VALUES ('40000000-0000-0000-0000-0000000000a1', '00000000-0000-0000-0000-00000000aaa1',
             '11000000-0000-0000-0000-0000000000a1', 7, false, 'published') $$,
  '55000', NULL, 'a published version without a release cannot be committed'
);
SET CONSTRAINTS agent_versions_requires_release DEFERRED;
SELECT throws_ok(
  $$ INSERT INTO agent_releases (account_id, agent_id, agent_version_id, version, digest, schema_version, artifact)
     VALUES ('00000000-0000-0000-0000-00000000aaa1', '40000000-0000-0000-0000-0000000000a1',
             '41000000-0000-0000-0000-0000000000b1', 8, 'sha256:' || repeat('d', 64), 1, 'not json') $$,
  '23514', NULL, 'a release artifact must be a JSON document'
);
SELECT col_type_is('agent_releases', 'artifact', 'text', 'the artifact is stored as the exact canonical text its digest covers');

-- Active versions: the thin serving selector -----------------------------------

INSERT INTO agent_rollouts (account_id, agent_id, agent_version_id, release_id, environment_id, environment_name)
SELECT '00000000-0000-0000-0000-00000000aaa1', '40000000-0000-0000-0000-0000000000a1',
       '41000000-0000-0000-0000-0000000000b1', '50000000-0000-0000-0000-0000000000b1', e.id, e.environment_name
  FROM environments e WHERE e.account_id = '00000000-0000-0000-0000-00000000aaa1' AND e.environment_name = 'dev';
SELECT is((SELECT generation FROM agent_rollouts WHERE environment_name = 'dev'
            AND account_id = '00000000-0000-0000-0000-00000000aaa1'), 1::bigint, 'the first assignment is generation 1');
SELECT throws_ok(
  $$ INSERT INTO agent_rollouts (account_id, agent_id, agent_version_id, environment_id, environment_name)
     SELECT '00000000-0000-0000-0000-00000000aaa1', '40000000-0000-0000-0000-0000000000a1',
            '41000000-0000-0000-0000-0000000000d1', e.id, e.environment_name
       FROM environments e WHERE e.account_id = '00000000-0000-0000-0000-00000000aaa1' AND e.environment_name = 'prod' $$,
  '55000', NULL, 'a working draft can never be active'
);
SELECT throws_ok(
  $$ INSERT INTO agent_rollouts (account_id, agent_id, agent_version_id, release_id, environment_id, environment_name)
     SELECT '00000000-0000-0000-0000-00000000aaa1', '40000000-0000-0000-0000-0000000000a1',
            '41000000-0000-0000-0000-0000000000b1', '50000000-0000-0000-0000-0000000000b1', e.id, e.environment_name
       FROM environments e WHERE e.account_id = '00000000-0000-0000-0000-00000000aaa2' AND e.environment_name = 'prod' $$,
  '23503', NULL, 'an account cannot activate into another account''s environment'
);
SELECT throws_ok(
  $$ INSERT INTO agent_rollouts (account_id, agent_id, agent_version_id, environment_id, environment_name)
     SELECT '00000000-0000-0000-0000-00000000aaa1', '40000000-0000-0000-0000-0000000000a1',
            '41000000-0000-0000-0000-0000000000b1', e.id, e.environment_name
       FROM environments e WHERE e.account_id = '00000000-0000-0000-0000-00000000aaa1' AND e.environment_name = 'stg' $$,
  '55000', NULL, 'a disabled environment cannot be activated into'
);
UPDATE agent_rollouts SET state = 'REVOKED'
 WHERE account_id = '00000000-0000-0000-0000-00000000aaa1' AND environment_name = 'dev';
SELECT is((SELECT generation FROM agent_rollouts WHERE environment_name = 'dev'
            AND account_id = '00000000-0000-0000-0000-00000000aaa1'), 2::bigint,
  'every change of the selector advances its generation');
UPDATE agent_rollouts SET state = 'ACTIVE'
 WHERE account_id = '00000000-0000-0000-0000-00000000aaa1' AND environment_name = 'dev';

-- A candidate next to the stable release (canary and blue/green, slice 3) -------------------

INSERT INTO agent_versions (id, agent_id, account_id, ai_model_version_id, prompt_version_id, version, is_working_draft, status)
VALUES ('41000000-0000-0000-0000-0000000000b9', '40000000-0000-0000-0000-0000000000a1',
        '00000000-0000-0000-0000-00000000aaa1', '11000000-0000-0000-0000-0000000000a1',
        '21000000-0000-0000-0000-0000000000a1', 9, false, 'published');
INSERT INTO agent_releases (id, account_id, agent_id, agent_version_id, version, digest, schema_version, artifact)
VALUES ('50000000-0000-0000-0000-0000000000b9', '00000000-0000-0000-0000-00000000aaa1',
        '40000000-0000-0000-0000-0000000000a1', '41000000-0000-0000-0000-0000000000b9', 9,
        'sha256:' || repeat('9', 64), 1, '{"kind":"AgentRelease9"}');

CREATE TEMP TABLE strategy_probe AS
  SELECT generation AS before FROM agent_rollouts WHERE environment_name = 'dev' AND account_id = '00000000-0000-0000-0000-00000000aaa1';

SELECT lives_ok(
  $$ UPDATE agent_rollouts SET candidate_version_id = '41000000-0000-0000-0000-0000000000b9',
            candidate_release_id = '50000000-0000-0000-0000-0000000000b9', strategy = 'canary',
            steps = '[{"percent": 5}, {"percent": 50, "pauseSeconds": 600}]'::jsonb
      WHERE environment_name = 'dev' AND account_id = '00000000-0000-0000-0000-00000000aaa1' $$,
  'a canary candidate with steps is stored next to the stable release');
SELECT is((SELECT generation FROM agent_rollouts WHERE environment_name = 'dev' AND account_id = '00000000-0000-0000-0000-00000000aaa1'), (SELECT before + 1 FROM strategy_probe), 'setting a candidate advances the generation');
SELECT lives_ok($$ UPDATE agent_rollouts SET current_step = 1 WHERE environment_name = 'dev' AND account_id = '00000000-0000-0000-0000-00000000aaa1' $$, 'a canary moves to its next step');
SELECT is((SELECT generation FROM agent_rollouts WHERE environment_name = 'dev' AND account_id = '00000000-0000-0000-0000-00000000aaa1'), (SELECT before + 2 FROM strategy_probe), 'a step change advances the generation');
SELECT lives_ok($$ UPDATE agent_rollouts SET paused = true WHERE environment_name = 'dev' AND account_id = '00000000-0000-0000-0000-00000000aaa1' $$, 'a rollout with a candidate can be paused');
SELECT is((SELECT generation FROM agent_rollouts WHERE environment_name = 'dev' AND account_id = '00000000-0000-0000-0000-00000000aaa1'), (SELECT before + 3 FROM strategy_probe), 'pausing advances the generation');

-- The clock of a step starts when the step or the candidate changes and when a pause ends.
UPDATE agent_rollouts SET step_started_at = now() - interval '1 hour' WHERE environment_name = 'dev' AND account_id = '00000000-0000-0000-0000-00000000aaa1';
UPDATE agent_rollouts SET paused = false WHERE environment_name = 'dev' AND account_id = '00000000-0000-0000-0000-00000000aaa1';
SELECT ok((SELECT step_started_at > now() - interval '1 minute' FROM agent_rollouts WHERE environment_name = 'dev' AND account_id = '00000000-0000-0000-0000-00000000aaa1'), 'ending a pause restarts the clock of the step');
UPDATE agent_rollouts SET step_started_at = now() - interval '1 hour' WHERE environment_name = 'dev' AND account_id = '00000000-0000-0000-0000-00000000aaa1';
UPDATE agent_rollouts SET current_step = 0 WHERE environment_name = 'dev' AND account_id = '00000000-0000-0000-0000-00000000aaa1';
SELECT ok((SELECT step_started_at > now() - interval '1 minute' FROM agent_rollouts WHERE environment_name = 'dev' AND account_id = '00000000-0000-0000-0000-00000000aaa1'), 'a new step restarts the clock');
UPDATE agent_rollouts SET step_started_at = now() - interval '1 hour' WHERE environment_name = 'dev' AND account_id = '00000000-0000-0000-0000-00000000aaa1';
UPDATE agent_rollouts SET updated_by = NULL WHERE environment_name = 'dev' AND account_id = '00000000-0000-0000-0000-00000000aaa1';
SELECT ok((SELECT step_started_at < now() - interval '30 minutes' FROM agent_rollouts WHERE environment_name = 'dev' AND account_id = '00000000-0000-0000-0000-00000000aaa1'), 'an unrelated update leaves the clock alone');
UPDATE agent_rollouts SET step_started_at = now() - interval '1 hour' WHERE environment_name = 'dev' AND account_id = '00000000-0000-0000-0000-00000000aaa1';
UPDATE agent_rollouts SET paused = true WHERE environment_name = 'dev' AND account_id = '00000000-0000-0000-0000-00000000aaa1';
SELECT ok((SELECT step_started_at < now() - interval '30 minutes' FROM agent_rollouts WHERE environment_name = 'dev' AND account_id = '00000000-0000-0000-0000-00000000aaa1'), 'starting a pause leaves the clock alone');
SELECT ok(has_table_privilege('robotelos_control', 'agent_rollout_revisions', 'INSERT'), 'the reconciler may record the deployments it makes');
SELECT ok(has_table_privilege('robotelos_control', 'outbox_events', 'DELETE'), 'the reconciler may remove the events it handled');
SELECT has_table('fleet_events', 'what fleets report is kept as events, apart from the audit trail');
SELECT is((SELECT count(*)::int FROM pg_policies WHERE tablename = 'fleet_events'), 3, 'fleets write their own, the reconciler prunes, an account reads its own');
SELECT ok(NOT has_table_privilege('robotelos_app', 'fleet_events', 'INSERT') AND NOT has_table_privilege('robotelos_app', 'fleet_events', 'DELETE'), 'an account can only read fleet events');
SELECT ok(has_table_privilege('robotelos_control', 'fleet_events', 'DELETE') AND NOT has_table_privilege('robotelos_control', 'fleet_events', 'UPDATE'), 'the reconciler may delete fleet events and never change one');
SELECT has_table('control_epoch', 'the control plane has an epoch');
SELECT is((SELECT count(*)::int FROM control_epoch), 1, 'there is exactly one epoch');
SELECT has_column('agent_rollout_observations', 'observed_candidate_digest', 'a fleet reports the candidate it applied');
SELECT has_column('agent_rollout_observations', 'observed_candidate_percent', 'a fleet reports the share it applied');
SELECT has_column('fleet_observed_objects', 'candidate_digest', 'the observation stream carries the candidate a fleet applied');
SELECT has_column('fleet_observed_objects', 'candidate_percent', 'the observation stream carries the share a fleet applied');
SELECT has_check('agent_rollout_observations', 'an applied split is a share of 0 to 100 percent of a named candidate');
SELECT has_column('agent_rollout_observations', 'observed_effective_revision', 'a fleet reports the revision its runtime stored');
SELECT has_column('agent_rollout_observations', 'observed_candidate_effective_revision', 'a fleet reports the candidate revision its runtime stored');
SELECT has_column('fleet_observed_objects', 'effective_revision', 'the observation stream carries the stored revision');
SELECT has_column('fleet_observed_objects', 'candidate_effective_revision', 'the observation stream carries the stored candidate revision');

SELECT throws_ok($$ UPDATE agent_rollouts SET current_step = 2 WHERE environment_name = 'dev' AND account_id = '00000000-0000-0000-0000-00000000aaa1' $$, '23514', NULL, 'a step beyond the last one is refused');
SELECT throws_ok($$ UPDATE agent_rollouts SET strategy = 'rolling' WHERE environment_name = 'dev' AND account_id = '00000000-0000-0000-0000-00000000aaa1' $$, '23514', NULL, 'the strategy is immediate, canary or blueGreen');
SELECT throws_ok($$ UPDATE agent_rollouts SET steps = '[]'::jsonb, current_step = 0 WHERE environment_name = 'dev' AND account_id = '00000000-0000-0000-0000-00000000aaa1' $$, '23514', NULL, 'a canary has at least one step');
SELECT throws_ok($$ UPDATE agent_rollouts SET candidate_release_id = release_id, candidate_version_id = agent_version_id WHERE environment_name = 'dev' AND account_id = '00000000-0000-0000-0000-00000000aaa1' $$,
  '23514', NULL, 'the candidate is never the stable release');
SELECT throws_ok($$ UPDATE agent_rollouts SET candidate_release_id = NULL WHERE environment_name = 'dev' AND account_id = '00000000-0000-0000-0000-00000000aaa1' $$, '23514', NULL, 'the candidate version and release come together');
SELECT throws_ok($$ UPDATE agent_rollouts SET state = 'REVOKED' WHERE environment_name = 'dev' AND account_id = '00000000-0000-0000-0000-00000000aaa1' $$, '23514', NULL, 'a stopped environment has no candidate');
SELECT fk_ok('agent_rollouts', ARRAY['candidate_release_id', 'candidate_version_id'], 'agent_releases', ARRAY['id', 'agent_version_id'],
  'the candidate release must belong to the candidate version');
SELECT throws_ok($$ UPDATE agent_rollouts SET strategy = 'blueGreen', steps = '[]'::jsonb, current_step = 0, match = '' WHERE environment_name = 'dev' AND account_id = '00000000-0000-0000-0000-00000000aaa1' $$,
  '23514', NULL, 'a blue/green needs a match');
SELECT lives_ok($$ UPDATE agent_rollouts SET strategy = 'blueGreen', steps = '[]'::jsonb, current_step = 0, match = 'robotelos.io/channel=preview', paused = false WHERE environment_name = 'dev' AND account_id = '00000000-0000-0000-0000-00000000aaa1' $$,
  'a blue/green with a match is stored');
SELECT throws_ok($$ UPDATE agent_rollouts SET steps = '[{"percent": 5}]'::jsonb WHERE environment_name = 'dev' AND account_id = '00000000-0000-0000-0000-00000000aaa1' $$, '23514', NULL, 'a blue/green has no steps');
SELECT lives_ok(
  $$ UPDATE agent_rollouts SET candidate_version_id = NULL, candidate_release_id = NULL, strategy = 'immediate', steps = '[]'::jsonb,
            match = '', auto_promote = false, current_step = 0, paused = false WHERE environment_name = 'dev' AND account_id = '00000000-0000-0000-0000-00000000aaa1' $$,
  'the candidate ends by clearing every field of the strategy');
SELECT throws_ok($$ UPDATE agent_rollouts SET strategy = 'canary' WHERE environment_name = 'dev' AND account_id = '00000000-0000-0000-0000-00000000aaa1' $$, '23514', NULL, 'a strategy without a candidate is refused');
SELECT has_column('promotion_requests', 'strategy', 'a promotion request carries its strategy');
DROP TABLE strategy_probe;

-- Promotion: the requester cannot approve their own request ----------------------

INSERT INTO promotion_requests (id, account_id, agent_id, release_id, source_environment_id, target_environment_id,
                                expected_target_generation, state, requested_by, requires_approval)
SELECT '60000000-0000-0000-0000-0000000000a1', '00000000-0000-0000-0000-00000000aaa1',
       '40000000-0000-0000-0000-0000000000a1', '50000000-0000-0000-0000-0000000000b1', s.id, t.id,
       0, 'awaiting_approval', '00000000-0000-0000-0000-0000000000a1', true
  FROM environments s, environments t
 WHERE s.account_id = '00000000-0000-0000-0000-00000000aaa1' AND s.environment_name = 'dev'
   AND t.account_id = '00000000-0000-0000-0000-00000000aaa1' AND t.environment_name = 'prod';
SELECT throws_ok(
  $$ INSERT INTO promotion_approvals (promotion_id, account_id, approver_id, decision, release_digest)
     VALUES ('60000000-0000-0000-0000-0000000000a1', '00000000-0000-0000-0000-00000000aaa1',
             '00000000-0000-0000-0000-0000000000a1', 'approved', 'sha256:' || repeat('a', 64)) $$,
  '55000', NULL, 'the requester cannot approve their own promotion'
);
SELECT throws_ok(
  $$ UPDATE promotion_requests SET state = 'done' WHERE id = '60000000-0000-0000-0000-0000000000a1' $$,
  '23514', NULL, 'a promotion state outside the workflow is refused'
);

-- Fleets ------------------------------------------------------------------------

INSERT INTO fleets (id, name, fleet_class) VALUES
  ('70000000-0000-0000-0000-0000000000f1', 'nonprod-1', 'nonprod'),
  ('70000000-0000-0000-0000-0000000000f2', 'prod-1', 'prod');
SELECT throws_ok(
  $$ INSERT INTO fleets (name, fleet_class) VALUES ('x', 'staging') $$,
  '23514', NULL, 'a fleet class is nonprod or prod'
);
INSERT INTO fleet_account_grants (fleet_id, account_id) VALUES
  ('70000000-0000-0000-0000-0000000000f1', '00000000-0000-0000-0000-00000000aaa1');
SELECT col_is_pk('fleet_account_grants', ARRAY['fleet_id', 'account_id'], 'a fleet is granted an account once');

-- Roles and row level security --------------------------------------------------

SELECT is((SELECT rolbypassrls OR rolsuper FROM pg_roles WHERE rolname = 'robotelos_control'), false,
  'the control worker role cannot bypass row level security');
SELECT is((SELECT rolbypassrls OR rolsuper FROM pg_roles WHERE rolname = 'robotelos_fleet'), false,
  'the fleet role cannot bypass row level security');

SET LOCAL ROLE robotelos_app;
SELECT set_config('robotelos.account_id', '00000000-0000-0000-0000-00000000aaa1', true);
SELECT is((SELECT count(*) FROM agents), 1::bigint, 'the application sees its own account''s agents');
SELECT is((SELECT count(*) FROM environments), 3::bigint, 'the application sees its own account''s environments');
SELECT set_config('robotelos.account_id', '00000000-0000-0000-0000-00000000aaa2', true);
SELECT is((SELECT count(*) FROM agents), 0::bigint, 'another account sees none of them');
SELECT is((SELECT count(*) FROM agent_versions), 0::bigint, 'another account sees none of their versions');
SELECT throws_ok(
  $$ INSERT INTO agents (account_id, name) VALUES ('00000000-0000-0000-0000-00000000aaa1', 'intruder') $$,
  '42501', NULL, 'an account cannot write rows for another account'
);
SELECT set_config('robotelos.account_id', '', true);
SELECT is((SELECT count(*) FROM agents), 0::bigint, 'with no account context nothing is visible');
SELECT set_config('robotelos.account_id', '00000000-0000-0000-0000-00000000aaa1', true);
SELECT throws_ok(
  $$ UPDATE agent_releases SET version = 9 $$,
  '42501', NULL, 'the application has no update right on releases'
);
SELECT throws_ok(
  $$ UPDATE environments SET environment_name = 'dev' WHERE environment_name = 'prod' $$,
  '42501', NULL, 'the application cannot rename a catalog environment, only switch staging on or off'
);
SELECT lives_ok(
  $$ UPDATE environments SET enabled = true WHERE environment_name = 'stg' $$,
  'the application can switch staging on'
);
SELECT throws_ok(
  $$ UPDATE audit_events SET action = 'x' $$,
  '42501', NULL, 'audit events are append-only for the application'
);
SELECT lives_ok(
  $$ INSERT INTO outbox_events (account_id, event_type, payload)
     VALUES ('00000000-0000-0000-0000-00000000aaa1', 'agent.version.created', '{}') $$,
  'the application appends an outbox event for its own account'
);
SELECT throws_ok(
  $$ UPDATE outbox_events SET processed_at = now() $$,
  '42501', NULL, 'the application cannot mark outbox events processed'
);
RESET ROLE;

-- The fleet role sees only the accounts its fleet was granted.
SET LOCAL ROLE robotelos_fleet;
SELECT set_config('robotelos.fleet_id', '70000000-0000-0000-0000-0000000000f1', true);
SELECT is((SELECT count(*) FROM agent_rollouts), 1::bigint, 'fleet 1 sees the active versions of its granted account');
SELECT is((SELECT count(*) FROM agent_releases), 2::bigint, 'fleet 1 reads the releases of its granted account');
SELECT set_config('robotelos.fleet_id', '70000000-0000-0000-0000-0000000000f2', true);
SELECT is((SELECT count(*) FROM agent_rollouts), 0::bigint, 'fleet 2 has no grant and sees nothing');
SELECT throws_ok(
  $$ INSERT INTO agent_rollout_observations (account_id, agent_id, environment_id, fleet_id, observed_generation, phase)
     VALUES ('00000000-0000-0000-0000-00000000aaa1', '40000000-0000-0000-0000-0000000000a1', gen_random_uuid(),
             '70000000-0000-0000-0000-0000000000f2', 1, 'Applied') $$,
  '42501', NULL, 'a fleet cannot report status for an account it was not granted'
);
SELECT throws_ok(
  $$ UPDATE agent_rollouts SET state = 'REVOKED' $$,
  '42501', NULL, 'a fleet can never change desired state'
);
RESET ROLE;

-- Revision notifications (migration 20261118120001) ----------------------------------------

SELECT has_function('fleet_revisions_notify', 'the notify function exists');
SELECT has_trigger('fleet_revisions', 'fleet_revisions_notify', 'a revision bump notifies the coordinators');
SELECT is(
  (SELECT tgtype & 1 = 1 AND tgtype & 4 = 4 AND tgtype & 16 = 16 FROM pg_trigger
    WHERE tgname = 'fleet_revisions_notify' AND tgrelid = 'fleet_revisions'::regclass),
  true, 'it fires after an insert or an update, for each row'
);
SELECT lives_ok(
  $$ UPDATE fleet_revisions SET revision = revision + 1 $$,
  'bumping a revision, with the trigger, does not fail'
);

-- Fleet observation (migration 20261118130001) -------------------------------------------

SELECT has_table(t) FROM unnest(ARRAY['fleet_observation_sessions', 'fleet_observed_objects']) AS t;

SELECT is_empty(
  $$ SELECT c.relname FROM pg_class c
      WHERE c.relnamespace = current_schema()::regnamespace AND c.relkind = 'r'
        AND c.relname IN ('fleet_observation_sessions', 'fleet_observed_objects')
        AND NOT (c.relrowsecurity AND c.relforcerowsecurity) $$,
  'row level security is enabled and forced on the observation tables'
);
SELECT table_privs_are('fleet_observed_objects', 'robotelos_fleet', ARRAY['DELETE', 'INSERT', 'SELECT', 'UPDATE'], 'a fleet writes its own observations');
SELECT table_privs_are('fleet_observed_objects', 'robotelos_control', ARRAY['SELECT'], 'the control plane reads observations');

SET LOCAL ROLE robotelos_fleet;
SELECT set_config('robotelos.fleet_id', '70000000-0000-0000-0000-0000000000f1', true);
SELECT lives_ok(
  $$ INSERT INTO fleet_observed_objects (fleet_id, kind, name, generation, phase, epoch, seq)
     VALUES ('70000000-0000-0000-0000-0000000000f1', 'pool', 'pool-1', 2, 'Ready', 'e1', 1) $$,
  'a fleet records what it observes'
);
SELECT throws_ok(
  $$ INSERT INTO fleet_observed_objects (fleet_id, kind, name, epoch, seq)
     VALUES ('70000000-0000-0000-0000-0000000000f2', 'pool', 'pool-2', 'e1', 1) $$,
  '42501', NULL, 'a fleet cannot record observations for another fleet'
);
SELECT throws_ok(
  $$ INSERT INTO fleet_observed_objects (fleet_id, kind, name, epoch, seq)
     VALUES ('70000000-0000-0000-0000-0000000000f1', 'pod', 'p', 'e1', 1) $$,
  '23514', NULL, 'an observation is of a release or a pool'
);
SELECT is((SELECT count(*)::int FROM fleet_observed_objects), 1, 'a fleet reads only its own observations');
RESET ROLE;

-- Audit trace ids (migration 20261118140001) ------------------------------------------------

SELECT has_column('audit_events', 'trace_id', 'an audit entry can name the trace that caused it');
SELECT col_is_null('audit_events', 'trace_id', 'the trace id is optional: not every request is traced');

-- Permissions as data (migration 20261118150001) -------------------------------------------------

SELECT is(
  (SELECT count(*)::int FROM role_permissions WHERE permission = 'promotions.review'), 2,
  'two roles may review a promotion: owner and maintainer');
SELECT ok(
  NOT EXISTS (SELECT 1 FROM role_permissions WHERE role IN ('developer', 'reporter', 'operator') AND permission IN ('promotions.review', 'deployments.manage', 'environments.manage')),
  'developers, reporters and operators cannot review promotions or manage deployments and environments');
SELECT ok(
  NOT EXISTS (SELECT 1 FROM role_permissions WHERE role IN ('reporter', 'operator') AND permission IN ('agents.create', 'agents.update', 'versions.publish', 'agents.deploy', 'evaluations.record', 'promotions.request')),
  'reporters and operators only read');
SELECT is(
  (SELECT count(DISTINCT role)::int FROM role_permissions WHERE permission IN ('agents.read', 'deployments.read', 'promotions.read')), 5,
  'every role can read');

-- Preview versions (migration 20261118160000) ------------------------------------------------

SELECT ok(
  (SELECT pg_get_constraintdef(oid) FROM pg_constraint WHERE conname = 'agent_versions_state_valid' AND conrelid = 'agent_versions'::regclass) LIKE '%preview%',
  'a version can be a preview');
SELECT ok(
  (SELECT pg_get_constraintdef(oid) FROM pg_constraint WHERE conname = 'agent_versions_state_valid' AND conrelid = 'agent_versions'::regclass) LIKE '%is_working_draft%version = 0%''draft''%',
  'a working draft is still only ever a draft');

-- Promotion policy on environments (migration 20261118170000) ---------------------------------

SELECT has_column('environments', 'promotion_min_approvals', 'an environment says how many approvals a promotion needs');
SELECT throws_ok(
  $$ UPDATE environments SET promotion_approver_roles = ARRAY['wizard'] $$,
  '23514', NULL, 'an approver role must be a known role');
SELECT throws_ok(
  $$ UPDATE environments SET promotion_min_approvals = 0 $$,
  '23514', NULL, 'a promotion needs at least one approval when approval is required');

-- Reading the audit trail (migration 20261118180000) -------------------------------------------------

SELECT results_eq(
  $$ SELECT role FROM role_permissions WHERE permission = 'audit.read' ORDER BY role $$,
  $$ VALUES ('maintainer'::varchar), ('owner'::varchar) $$,
  'only owners and maintainers may read the audit trail');

SELECT * FROM finish();
ROLLBACK;
