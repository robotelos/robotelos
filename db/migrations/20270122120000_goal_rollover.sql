-- A conversation is a segment with a bounded lifetime (ADR 0004): when the next one follows, the goals are told there as well
-- (ADR 0064 decision 1, robotelos/robotelos#594). The successor is complete once the old segment names it, so that is what marks; the
-- publisher follows the chain to its latest segment.

CREATE OR REPLACE FUNCTION robotelos_mark_goals_of_segment() RETURNS trigger
    LANGUAGE plpgsql SET search_path FROM CURRENT AS $$
BEGIN
    UPDATE robotelos_goal_marks AS m
       SET version = m.version + 1, retry_at = NULL, touched_at = clock_timestamp(),
           changed_at = CASE WHEN m.published < m.version THEN m.changed_at ELSE now() END
     WHERE m.account_id = NEW.account_id
       AND m.principal IN (SELECT participant_id FROM robotelos_conversation_members
                            WHERE conversation_id = NEW.conversation_id AND membership = 'join');
    RETURN NULL;
END
$$;

DROP TRIGGER IF EXISTS robotelos_mark_goals_of_segment ON robotelos_conversation_events;
CREATE TRIGGER robotelos_mark_goals_of_segment AFTER INSERT ON robotelos_conversation_events FOR EACH ROW
    WHEN (NEW.event_type = 'robotelos.conversation' AND NEW.event -> 'content' ->> 'successor' IS NOT NULL)
    EXECUTE FUNCTION robotelos_mark_goals_of_segment();
