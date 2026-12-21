-- A wait until a time (epic #592): a run that watches or waits does not keep a worker busy. It parks with an open wait of
-- kind TIMER whose expires_at is when it is due, and the engine wakes it then (the release of a run takes the earliest
-- expires_at of its open waits). The row is written by the engine in the decision that parks the run and resolved when
-- the time has come; it holds no request and no question, so those columns carry empty values.

ALTER TABLE robotelos_engine_waits DROP CONSTRAINT IF EXISTS robotelos_engine_waits_kind_check;
ALTER TABLE robotelos_engine_waits ADD CONSTRAINT robotelos_engine_waits_kind_check CHECK (kind IN ('INPUT', 'APPROVAL', 'TIMER'));
