-- Row growth of long watches (epic #592, M8). A watch parks on one TIMER wait per cycle; a resolved TIMER wait is read by nothing (the
-- wake-up and the leaf read only open ones), so the resolved TIMER waits of a run are deleted when it parks again
-- (runtime/dataplane/engine/observe.go, parkObservations). The engine has no DELETE on the waits; this function can delete nothing else.
CREATE OR REPLACE FUNCTION robotelos_compact_timers(p_run text)
    RETURNS integer LANGUAGE plpgsql SECURITY DEFINER SET search_path FROM CURRENT
AS $$
DECLARE
    n integer;
BEGIN
    DELETE FROM robotelos_engine_waits WHERE run_id = p_run AND kind = 'TIMER' AND status = 'RESOLVED';
    GET DIAGNOSTICS n = ROW_COUNT;
    RETURN n;
END $$;
REVOKE ALL ON FUNCTION robotelos_compact_timers(text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION robotelos_compact_timers(text) TO robotelos_engine;
