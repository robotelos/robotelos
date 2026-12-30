-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- A personal assistant's conversation follows the eligible release (ADR 0063 decision 1, robotelos/robotelos#593).
--
-- The pin of a conversation stays as it is: written once, never changed. For a conversation of a personal agent it
-- also says that the conversation follows: every admission chooses the release the rollout makes eligible now,
-- instead of the pinned one, so a bug fix or a security fix reaches a conversation that lasts for months. The flag is
-- written with the first pin and never changes, so a conversation that existed before its agent became personal stays
-- on its first pin (ADR 0063 decision 5).

ALTER TABLE conversation_releases ADD COLUMN IF NOT EXISTS follows boolean NOT NULL DEFAULT false;
