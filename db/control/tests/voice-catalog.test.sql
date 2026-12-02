-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

BEGIN;
SELECT plan(5);

SELECT has_table('voice_catalog');
SELECT ok((SELECT relrowsecurity AND relforcerowsecurity FROM pg_class WHERE oid = 'voice_catalog'::regclass), 'voice catalog forces row level security');
SELECT policies_are('voice_catalog', ARRAY['voice_catalog_control','voice_catalog_app_read'], 'control and workspace reads have separate policies');

INSERT INTO voice_catalog (provider, provider_voice_id, display_name, is_curated) VALUES
  ('test', 'approved', 'Approved voice', true),
  ('test', 'unapproved', 'Unapproved voice', false);
SET LOCAL ROLE robotelos_app;
SELECT is((SELECT count(*)::int FROM voice_catalog), 1, 'workspaces can read only approved catalog rows');
RESET ROLE;
SET LOCAL ROLE robotelos_control;
SELECT lives_ok($$ UPDATE voice_catalog SET is_curated = true WHERE provider_voice_id = 'unapproved' $$, 'control plane can curate global catalog rows');
SELECT * FROM finish();
ROLLBACK;
