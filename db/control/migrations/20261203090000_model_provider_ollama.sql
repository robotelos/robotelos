-- A model may name a local Ollama server (provider ollama) that takes no credential (auth strategy none).
--
-- The provider and auth strategy checks of 20261117110000_ai_models.sql are unnamed inline checks (Postgres names them
-- ai_model_versions_provider_check and ai_model_versions_auth_strategy_check) and 20261118320000_models.sql repeated them as
-- ai_model_versions_provider_valid and ai_model_versions_auth_strategy_valid. All four are dropped and the two named ones
-- re-added with the new value sets. A third check pairs them: auth strategy none belongs to provider ollama and to nothing
-- else, provider ollama takes none and nothing else, and a none model holds no secret reference (secret_ref stays NULL;
-- ai_model_versions_secret_ref_is_a_reference already allows NULL).
--
-- The new sets contain the old ones and no row can use ollama or none yet, so every existing row satisfies the new checks.
-- They are therefore added NOT VALID, as the folder does, and then validated in the same file. Running the file again drops
-- and re-adds them the same way.

ALTER TABLE ai_model_versions DROP CONSTRAINT IF EXISTS ai_model_versions_provider_check;
ALTER TABLE ai_model_versions DROP CONSTRAINT IF EXISTS ai_model_versions_auth_strategy_check;
ALTER TABLE ai_model_versions DROP CONSTRAINT IF EXISTS ai_model_versions_provider_valid;
ALTER TABLE ai_model_versions DROP CONSTRAINT IF EXISTS ai_model_versions_auth_strategy_valid;
ALTER TABLE ai_model_versions DROP CONSTRAINT IF EXISTS ai_model_versions_none_pairs_ollama;

ALTER TABLE ai_model_versions ADD CONSTRAINT ai_model_versions_provider_valid
    CHECK (provider IN ('openai', 'azure', 'anthropic', 'google', 'aws', 'huggingface', 'cohere', 'ollama')) NOT VALID;
ALTER TABLE ai_model_versions ADD CONSTRAINT ai_model_versions_auth_strategy_valid
    CHECK (auth_strategy IN ('api_key', 'iam', 'service_account', 'oauth', 'none')) NOT VALID;
ALTER TABLE ai_model_versions ADD CONSTRAINT ai_model_versions_none_pairs_ollama
    CHECK ((auth_strategy = 'none') = (provider = 'ollama') AND (auth_strategy <> 'none' OR secret_ref IS NULL)) NOT VALID;

ALTER TABLE ai_model_versions VALIDATE CONSTRAINT ai_model_versions_provider_valid;
ALTER TABLE ai_model_versions VALIDATE CONSTRAINT ai_model_versions_auth_strategy_valid;
ALTER TABLE ai_model_versions VALIDATE CONSTRAINT ai_model_versions_none_pairs_ollama;
