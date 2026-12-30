-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- Setting an allowance holds no database transaction while the meter is called (robotelos/robotelos#764).
--
--   * A save writes the row in a short transaction and commits; the meter is called afterwards with no transaction open. Whether
--     the meter holds the saved value is recorded on the row, never assumed.
--   * apply_seq grows by one with every save and every re-apply and never goes back, also when a refused save restores the
--     previous credits and version: a value of it is never reused. applied_seq is the apply_seq the meter confirmed; refused_seq is
--     the apply_seq the meter refused because a plan manages the allowance. The state is derived from them and stored nowhere
--     else: applied when applied_seq = apply_seq, refused by the plan when refused_seq = apply_seq, otherwise waiting for the meter.
--   * One caller at a time changes the account's grants in the meter: it claims the row with a token that is new for every claim
--     and the time the claim ends. Every record of a result carries the token, the apply_seq it claimed and an unended claim, so a
--     caller that stalled or whose row was saved again since changes nothing. next_attempt_at, attempts and last_error are the
--     back-off of the background pass of the usage role.
--   * Every existing row was written only after the meter accepted it, so it counts as applied: applied_seq is added with the
--     default 1, the default of apply_seq, which fills the existing rows in the statement that adds the column (no UPDATE, so row
--     level security does not decide which rows are filled). New rows then start at 0. The columns are added together and only
--     when applied_seq is missing, so a second run of this file marks no waiting row applied.
--   * The control role already reads and updates the table, and the usage role connects as it: the grants and policies stay.
--
-- Rollback: a control plane older than this migration ignores the columns and calls the meter inside its transaction as before; it
-- never bumps apply_seq, so a row it saves keeps the state it had (see the rollout note of the pull request).

DO $$
BEGIN
    IF NOT EXISTS (SELECT FROM information_schema.columns
                   WHERE table_schema = current_schema() AND table_name = 'usage_allowances' AND column_name = 'applied_seq') THEN
        ALTER TABLE usage_allowances
            ADD COLUMN IF NOT EXISTS apply_seq bigint NOT NULL DEFAULT 1,
            ADD COLUMN applied_seq bigint NOT NULL DEFAULT 1,
            ADD COLUMN IF NOT EXISTS refused_seq bigint,
            ADD COLUMN IF NOT EXISTS claim_token uuid,
            ADD COLUMN IF NOT EXISTS claim_until timestamptz,
            ADD COLUMN IF NOT EXISTS next_attempt_at timestamptz NOT NULL DEFAULT now(),
            ADD COLUMN IF NOT EXISTS attempts integer NOT NULL DEFAULT 0,
            ADD COLUMN IF NOT EXISTS last_error text NOT NULL DEFAULT '';
        ALTER TABLE usage_allowances ALTER COLUMN applied_seq SET DEFAULT 0;
    END IF;
END $$;

ALTER TABLE usage_allowances DROP CONSTRAINT IF EXISTS usage_allowances_claim_whole;
ALTER TABLE usage_allowances ADD CONSTRAINT usage_allowances_claim_whole CHECK ((claim_token IS NULL) = (claim_until IS NULL));
ALTER TABLE usage_allowances DROP CONSTRAINT IF EXISTS usage_allowances_seq_order;
ALTER TABLE usage_allowances ADD CONSTRAINT usage_allowances_seq_order
    CHECK (apply_seq >= 1 AND applied_seq >= 0 AND applied_seq <= apply_seq AND (refused_seq IS NULL OR refused_seq <= apply_seq));
ALTER TABLE usage_allowances DROP CONSTRAINT IF EXISTS usage_allowances_attempts;
ALTER TABLE usage_allowances ADD CONSTRAINT usage_allowances_attempts CHECK (attempts >= 0);
CREATE INDEX IF NOT EXISTS usage_allowances_waiting ON usage_allowances (next_attempt_at) WHERE applied_seq < apply_seq;
