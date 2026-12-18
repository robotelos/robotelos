-- Delivery of a due reminder (epic #592, proactive delivery).
--
-- A reminder was only ever written. It now says where it is to be told, and records that it was:
--
--   * conversation_id is the conversation whose run created the reminder. A reminder that was
--     created before this column has none and is never delivered: nothing is guessed.
--   * delivered_at is set after the message of the reminder is in the conversation. The message
--     itself has a stable event id (reminder:<reminder_id>), so a crash between the two steps, or
--     two engine processes, store one message.
--   * refused_at is set when the conversation refuses the message (it is gone, or belongs to
--     another account), so that one such row does not hold back the rows behind it.
--
-- The engine role changes these three columns and nothing else of a reminder.

ALTER TABLE robotelos_reminders ADD COLUMN IF NOT EXISTS conversation_id text;
ALTER TABLE robotelos_reminders ADD COLUMN IF NOT EXISTS delivered_at timestamptz;
ALTER TABLE robotelos_reminders ADD COLUMN IF NOT EXISTS refused_at timestamptz;

GRANT UPDATE (delivered_at, refused_at) ON robotelos_reminders TO robotelos_engine;

CREATE INDEX IF NOT EXISTS robotelos_reminders_undelivered ON robotelos_reminders (remind_at)
    WHERE delivered_at IS NULL AND refused_at IS NULL AND conversation_id IS NOT NULL;
