-- A turn has a budget of releases as well as of attempts (review of PR #8).
--
-- A worker that cannot start a turn gives the claim back, and the claim does not count
-- as an attempt. Without a bound, a turn whose history can never be read would be
-- released and claimed again forever. releases counts those give-backs; once it reaches
-- the server's limit the release is refused and the claim expires as usual.

ALTER TABLE robotelos_agent_turns ADD COLUMN IF NOT EXISTS releases integer NOT NULL DEFAULT 0;
