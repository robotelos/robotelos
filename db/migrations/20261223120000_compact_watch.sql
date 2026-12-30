-- Compaction of watch readings (epic #592, M7, R7; runtime/dataplane/engine/compact.go). The engine has no DELETE on the ledger. This
-- function deletes, for one run and one watch step (the Operation key base), the settled readings (SUCCEEDED or FAILED capability
-- Operations named base#<cycle>) of a cycle below keep_from, except the baseline reading. Nothing else can be deleted through it.
CREATE OR REPLACE FUNCTION robotelos_compact_watch(p_run text, p_base text, p_keep_from integer, p_baseline text)
    RETURNS integer LANGUAGE plpgsql SECURITY DEFINER SET search_path FROM CURRENT
AS $$
DECLARE
    n integer;
BEGIN
    DELETE FROM robotelos_engine_operations
     WHERE run_id = p_run
       AND kind = 'capability'
       AND state IN ('SUCCEEDED', 'FAILED')
       AND left(op_key, length(p_base) + 1) = p_base || '#'
       AND substr(op_key, length(p_base) + 2) ~ '^[0-9]{1,9}$'
       AND substr(op_key, length(p_base) + 2)::integer < p_keep_from
       AND op_key <> coalesce(p_baseline, '');
    GET DIAGNOSTICS n = ROW_COUNT;
    RETURN n;
END $$;
REVOKE ALL ON FUNCTION robotelos_compact_watch(text, text, integer, text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION robotelos_compact_watch(text, text, integer, text) TO robotelos_engine;
