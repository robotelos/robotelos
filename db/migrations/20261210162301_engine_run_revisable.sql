-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- A paused run says whether it stopped for a business reason that a revised plan could take up
-- (robotelos/robotelos#293): a step was refused with evidence that nothing was done (NOT_APPLIED), or the steps
-- were carried out and the goal's criteria were not met, and no effect is in doubt. Every other pause (an
-- unknown outcome, a failed report, an internal fault, a declined approval, a dropped outcome) is for an
-- operator and stays false. The engine writes the mark with every pause, in the transaction of the pause; only
-- a PAUSED run can carry it, so an UPDATE that leaves PAUSED has to clear it. Nothing resumes from it yet.
-- Additive, no backfill: an older paused run is not revisable. The application keeps its table-level SELECT
-- and gets no UPDATE.
ALTER TABLE robotelos_engine_runs ADD COLUMN IF NOT EXISTS revisable boolean NOT NULL DEFAULT false;
ALTER TABLE robotelos_engine_runs DROP CONSTRAINT IF EXISTS robotelos_engine_runs_revisable_check;
ALTER TABLE robotelos_engine_runs ADD CONSTRAINT robotelos_engine_runs_revisable_check
  CHECK (NOT revisable OR status = 'PAUSED');
