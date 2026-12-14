-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- No runtime pool may have a name shaped like a UUID (8-4-4-4-12 hex digits, any case), because a pool is fetched,
-- replaced and deleted by name and a reference of that shape is read as an id (issue #478, the rule of issue #230).
-- The fleet service refuses such a name (core.CheckNameIsNoID) and PutRuntimePoolRequest declares it (CEL rule
-- name.not_uuid); this constraint is the last resort.
--
-- This migration renames and deletes nothing. When runtime_pool_intents already holds such a name, in any state
-- (a pool marked DELETING keeps its row), it stops with an error that lists every offending pool (fleet, pool name,
-- id, state), and a person renames them by SQL as the table owner before the migration is run again. No rename
-- operation exists, and `pool delete` only marks a pool DELETING: it does not remove the row.
--
-- Safe to run twice: the listing changes nothing, and the constraint is added only when it does not exist. Adding a
-- validated constraint locks the table for writes while the rows are checked.

DO $$
DECLARE
    offenders text;
BEGIN
    SELECT string_agg(format('fleet %s (%s): pool %s, id %s, state %s', f.name, f.id, p.name, p.id, p.state), E'\n'
                      ORDER BY f.name, p.name) INTO offenders
      FROM runtime_pool_intents p
      JOIN fleets f ON f.id = p.fleet_id
     WHERE p.name ~ '^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$';
    IF offenders IS NOT NULL THEN
        RAISE EXCEPTION 'a name must not look like an id (8-4-4-4-12 hex digits); rename these runtime pools by SQL as the table owner before migrating (`pool delete` does not remove the row; nothing was changed):%', E'\n' || offenders
            USING ERRCODE = 'check_violation';
    END IF;
END
$$;

DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_constraint
                    WHERE conname = 'runtime_pool_intents_name_not_uuid' AND conrelid = 'runtime_pool_intents'::regclass) THEN
        ALTER TABLE runtime_pool_intents ADD CONSTRAINT runtime_pool_intents_name_not_uuid
            CHECK (name !~ '^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$');
    END IF;
END
$$;
