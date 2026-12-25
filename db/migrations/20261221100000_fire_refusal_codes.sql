-- An Operation that was refused at the moment it was to be sent (authority or definition changed since the plan was made) ends FAILED with a
-- code of its own, so that the person is told why and no alternative is tried as if a provider had said no. Additive: the set of
-- outcome codes of migration 20261210120000 grows by three: APPROVAL_WITHDRAWN is an allowance that was revoked or no longer covers what is to be sent.
ALTER TABLE robotelos_engine_operations DROP CONSTRAINT IF EXISTS robotelos_engine_operations_outcome_code_check;
ALTER TABLE robotelos_engine_operations ADD CONSTRAINT robotelos_engine_operations_outcome_code_check
  CHECK (outcome_code IN ('', 'NOT_APPLIED', 'RESULT_UNREADABLE', 'NOT_ALLOWED', 'CAPABILITY_CHANGED', 'APPROVAL_WITHDRAWN'));
