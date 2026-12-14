-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- A question that could not be told (docs/architecture/design-lost-question.md, L1b; issue #40). When the report that asks a step's
-- question gives up, the run does not pause: it sleeps on the question, and the person's next message carries it.
--
--   untold_since    set by the engine, in the transaction in which the report that asks gives up, on the open questions of the run's
--                   steps; cleared by the engine when a later report that asks succeeds, and by the application when the agent's reply
--                   asked the question. NULL: the question was told.
--   untold_trigger  the message whose reply told the question, written with the clear: when that same message is processed again (a
--                   lost lease, a reply that is made again), its reply asks the question again.
--
-- Both are nullable and have no default, so a row of an older binary is a question that was told. The application role already has
-- UPDATE on the table and the account_isolation policy (20261118120000_engine_waits.sql): no grant and no policy are added. Writing them
-- does not raise the question's version, so an answer that is open stays current.
ALTER TABLE robotelos_engine_waits
    ADD COLUMN IF NOT EXISTS untold_since timestamptz,
    ADD COLUMN IF NOT EXISTS untold_trigger text;
