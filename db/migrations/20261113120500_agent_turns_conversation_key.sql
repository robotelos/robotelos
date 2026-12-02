-- Prepare the agent turn queue for sharding by conversation (ADR 0003).
--
-- Citus (and any sharding by conversation_id) requires every unique constraint on a
-- distributed table to include the distribution column. The turn id alone was the
-- primary key; the key is now (conversation_id, turn_id). Turn ids stay unique in
-- practice, but lookups must name the conversation so a statement is routed to
-- one shard.

ALTER TABLE robotelos_agent_turns DROP CONSTRAINT robotelos_agent_turns_pkey;
ALTER TABLE robotelos_agent_turns ADD PRIMARY KEY (conversation_id, turn_id);
