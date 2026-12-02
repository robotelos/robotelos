-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- active_releases -> serving_releases: the pointer to the stable release (and the candidate) that new
-- conversations in an environment are served from. Constraints, trigger and function are renamed with it.

DO $$
DECLARE r record;
BEGIN
    IF to_regclass('active_releases') IS NULL THEN
        RETURN;
    END IF;
    IF to_regclass('serving_releases') IS NOT NULL THEN
        -- The earlier migrations ran again (they are written to run twice) and created the old table
        -- empty next to the renamed one. Drop that empty copy; refuse if it holds anything.
        IF EXISTS (SELECT 1 FROM active_releases) THEN
            RAISE EXCEPTION 'both active_releases and serving_releases exist and active_releases is not empty';
        END IF;
        DROP TABLE active_releases;
        RETURN;
    END IF;
    ALTER TABLE active_releases RENAME TO serving_releases;
    FOR r IN SELECT conname FROM pg_constraint
             WHERE conrelid = 'serving_releases'::regclass AND conname LIKE 'active_releases%' LOOP
        EXECUTE format('ALTER TABLE serving_releases RENAME CONSTRAINT %I TO %I', r.conname,
                       replace(r.conname, 'active_releases', 'serving_releases'));
    END LOOP;
    FOR r IN SELECT tgname FROM pg_trigger
             WHERE tgrelid = 'serving_releases'::regclass AND NOT tgisinternal AND tgname LIKE 'active_releases%' LOOP
        EXECUTE format('ALTER TRIGGER %I ON serving_releases RENAME TO %I', r.tgname,
                       replace(r.tgname, 'active_releases', 'serving_releases'));
    END LOOP;
END
$$;

DO $$
BEGIN
    IF to_regprocedure('active_releases_forward_only()') IS NOT NULL THEN
        IF to_regprocedure('serving_releases_forward_only()') IS NULL THEN
            ALTER FUNCTION active_releases_forward_only() RENAME TO serving_releases_forward_only;
        ELSE
            DROP FUNCTION active_releases_forward_only(); -- a copy the earlier migrations re-created
        END IF;
    END IF;
END
$$;
