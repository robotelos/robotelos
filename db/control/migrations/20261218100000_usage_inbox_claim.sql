-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- The usage forwarder claims inbox rows instead of locking them for the length of a meter call (robotelos/robotelos#755).
--
--   * A forwarder claims a batch in one short statement: it writes a token that is new for every claim and the time the claim
--     ends. It then calls the meter with no transaction open, and records the result in a second short transaction that only
--     changes rows that still carry its token, whose claim has not ended and that are not forwarded yet.
--   * A row whose claim ended is free again: a forwarder that died or stalled hands its rows to the next one.
--   * Both columns are NULL on a row nobody claims, which is every existing row. The control role already updates the table, so
--     the grants stay as they are; a fleet still changes nothing.
--
-- Rollback: a control plane older than this migration ignores both columns and locks rows as before; the columns can stay.

ALTER TABLE usage_inbox ADD COLUMN IF NOT EXISTS claim_token text;
ALTER TABLE usage_inbox ADD COLUMN IF NOT EXISTS claim_until timestamptz;
ALTER TABLE usage_inbox DROP CONSTRAINT IF EXISTS usage_inbox_claim_whole;
ALTER TABLE usage_inbox ADD CONSTRAINT usage_inbox_claim_whole CHECK ((claim_token IS NULL) = (claim_until IS NULL));
