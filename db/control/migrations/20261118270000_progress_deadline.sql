-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- How long a deployment may stay Degraded before it fails is data on the environment (review M1).
--
-- A fleet that reports Degraded is a condition, not an outcome, until this many seconds after the deployment
-- started: a probe that flakes once must not fail a production promotion for good. 0 fails at once. The default
-- is five minutes. It is changed with the promotion policy, by whoever holds environments.manage.
ALTER TABLE environments ADD COLUMN IF NOT EXISTS progress_deadline_seconds integer NOT NULL DEFAULT 300;

ALTER TABLE environments DROP CONSTRAINT IF EXISTS environments_progress_deadline_valid;
ALTER TABLE environments ADD CONSTRAINT environments_progress_deadline_valid CHECK (progress_deadline_seconds BETWEEN 0 AND 86400);

GRANT UPDATE (progress_deadline_seconds) ON environments TO robotelos_app;
