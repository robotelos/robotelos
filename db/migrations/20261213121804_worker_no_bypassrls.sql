-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0
-- The worker group no longer bypasses row level security (issue robotelos/robotelos#446).
--
-- Migration 20261113120200 created robotelos_worker with BYPASSRLS. Since migration
-- 20261113120800 the worker reaches its tables through policies of its own
-- (worker_select, worker_update, worker_insert on the turn queue, the executions,
-- their events and the dispatch outbox), and its grants still limit it to those
-- tables. The bypass is therefore not needed, and it made `robotelos-migrate roles`
-- refuse the group: a login that joins a group with BYPASSRLS can SET ROLE to it
-- and leave row level security behind. This migration removes the attribute. It
-- supersedes the comments in 20261113120200 and 20261113120400 that say the worker
-- bypasses row level security; those applied files stay as they are.
--
-- Roles are cluster-wide, but the migration lock is per database, so another
-- database of the same cluster can run this migration at the same moment. The
-- ALTER that loses that race waits and then fails with "tuple concurrently
-- updated" (SQLSTATE XX000); the block catches only that and checks again.
--
-- The ALTER runs only while the role still has BYPASSRLS. Since PostgreSQL 16 a
-- role without BYPASSRLS may not give any BYPASSRLS clause, not even one that
-- changes nothing, so an owner with CREATEROLE but without BYPASSRLS passes when
-- the role is already plain and fails with a permission error otherwise.
--
-- The last check fails closed: if robotelos_worker still has BYPASSRLS here (for
-- example under REPEATABLE READ, where the re-check cannot see the other
-- database's commit), the migration stops and can be run again. It is safe to run
-- twice.

DO $$
BEGIN
    IF EXISTS (SELECT FROM pg_roles WHERE rolname = 'robotelos_worker' AND rolbypassrls) THEN
        BEGIN
            ALTER ROLE robotelos_worker NOBYPASSRLS;
        EXCEPTION WHEN internal_error THEN
            NULL; -- another database altered the role first (roles are cluster-wide); checked below
        END;
    END IF;
    IF EXISTS (SELECT FROM pg_roles WHERE rolname = 'robotelos_worker' AND rolbypassrls) THEN
        RAISE EXCEPTION 'robotelos_worker still bypasses row level security; run the migration again'
            USING ERRCODE = 'object_not_in_prerequisite_state';
    END IF;
END
$$;
