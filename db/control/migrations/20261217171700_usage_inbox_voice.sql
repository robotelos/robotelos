-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- The usage inbox keeps the length of a voice call a fleet reports (ADR 0041, slice S8). A row with seconds is a voice call and
-- carries no tokens; every other row is a model call.

ALTER TABLE usage_inbox ADD COLUMN IF NOT EXISTS voice_seconds bigint NOT NULL DEFAULT 0;
ALTER TABLE usage_inbox DROP CONSTRAINT IF EXISTS usage_inbox_voice_valid;
ALTER TABLE usage_inbox ADD CONSTRAINT usage_inbox_voice_valid CHECK (
    voice_seconds >= 0 AND (voice_seconds = 0 OR (input_tokens = 0 AND output_tokens = 0 AND cached_input_tokens = 0 AND reasoning_tokens = 0)));
