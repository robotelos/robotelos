-- The application may read the goals of its own account (docs/architecture/goal-planner-behavior-plan.md).
--
-- A person's goals are shown to them and counted by the read-only inspection of a conversation
-- (runtime/internal/inspect). The application never writes a goal: the engine does, as before.

GRANT SELECT ON robotelos_goals TO robotelos_app;

DROP POLICY IF EXISTS account_isolation ON robotelos_goals;
CREATE POLICY account_isolation ON robotelos_goals FOR SELECT TO robotelos_app
    USING (account_id = (SELECT NULLIF(current_setting('robotelos.account_id', true), '')));
