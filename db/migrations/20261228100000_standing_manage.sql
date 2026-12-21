-- A person manages their standing goals in words (robotelos/robotelos#829): list, pause, resume, end.
--
--   * failure_seen_slot: a resume after a failed round marks that round as seen, so the pause after a failure is not made again for it.
--   * last_change_key: the idempotency key of the last change a person made, so a repeated attempt of the same call changes nothing twice
--     (a resume with more rounds would otherwise add them twice).

ALTER TABLE robotelos_standing_goals ADD COLUMN IF NOT EXISTS failure_seen_slot bigint NOT NULL DEFAULT 0;
ALTER TABLE robotelos_standing_goals ADD COLUMN IF NOT EXISTS last_change_key text NOT NULL DEFAULT '';
