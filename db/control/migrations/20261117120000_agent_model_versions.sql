-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- What agents need from the AI models of 20261117110000_ai_models.sql: the parameters and the secret reference that a
-- compiled release carries, a key the agent versions can point at, and the foreign key itself. The Models API owns the
-- rows; compiling an agent version copies provider, model, parameters and secret reference into the release, so a later
-- change to a model never alters a release that was already built.

ALTER TABLE ai_model_versions ADD COLUMN IF NOT EXISTS parameters jsonb NOT NULL DEFAULT '{}'::jsonb;
-- A reference to a secret in an external secret store, never the secret itself. A version whose credential the Models
-- API keeps sealed in credential_ciphertext leaves it empty.
ALTER TABLE ai_model_versions ADD COLUMN IF NOT EXISTS secret_ref text;

DO $$
BEGIN
    ALTER TABLE ai_model_versions
        ADD CONSTRAINT ai_model_versions_parameters_object CHECK (jsonb_typeof(parameters) = 'object');
EXCEPTION
    WHEN duplicate_object THEN NULL;
END
$$;

DO $$
BEGIN
    ALTER TABLE ai_model_versions
        ADD CONSTRAINT ai_model_versions_id_account_key UNIQUE (id, account_id);
EXCEPTION
    WHEN duplicate_object OR duplicate_table THEN NULL;
END
$$;

DO $$
BEGIN
    ALTER TABLE agent_versions
        ADD CONSTRAINT agent_versions_model_fk FOREIGN KEY (ai_model_version_id, account_id)
        REFERENCES ai_model_versions(id, account_id) ON DELETE RESTRICT;
EXCEPTION
    WHEN duplicate_object THEN NULL;
END
$$;

-- The control worker reads models and their versions across accounts to compile and activate releases.
GRANT SELECT ON ai_models, ai_model_versions TO robotelos_control;
