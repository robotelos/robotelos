-- What runs for a person (robotelos/robotelos#597): schedule.list and its changes find the standing goals of the conversation asked in and
-- those the person set up in any conversation of the account. These indexes keep both lookups small however many schedules an account has.

CREATE INDEX IF NOT EXISTS robotelos_standing_goals_conversation ON robotelos_standing_goals (account_id, conversation_id);
CREATE INDEX IF NOT EXISTS robotelos_standing_goals_starter ON robotelos_standing_goals (account_id, (request->'origin'->>'Subject'));
