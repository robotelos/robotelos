-- An allowance may name a standing goal (robotelos/robotelos#837, ADR 0052 decision 6). A round of a standing goal runs unattended, so it
-- may use only an allowance that names that goal; an allowance that names none is for the work a person starts, and never lets a schedule
-- write unasked. An allowance that names a goal is for that goal's rounds only.

ALTER TABLE robotelos_allowances ADD COLUMN IF NOT EXISTS standing_id text REFERENCES robotelos_standing_goals (standing_id);

DROP INDEX IF EXISTS robotelos_allowances_lookup;
CREATE INDEX IF NOT EXISTS robotelos_allowances_lookup ON robotelos_allowances (account_id, principal_id, capability, standing_id) WHERE revoked_at IS NULL;
