-- robotelos:online
-- The open work of an owner is found in every conversation (ADR 0065 decision 4, robotelos/robotelos#594 slice 0b): runs by account
-- and owner, built without blocking inserts. Goals and standing goals are reached through their runs, and the standing goals of an
-- owner are few.
CREATE INDEX CONCURRENTLY IF NOT EXISTS robotelos_engine_runs_by_owner
    ON robotelos_engine_runs (account_id, owner_principal, owner_agent, created_at) WHERE owner_principal IS NOT NULL;
