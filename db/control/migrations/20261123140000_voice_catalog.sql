-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- Platform-global reference voices. Withdrawn entries remain for historical
-- agent versions; curation controls whether workspace agents may select one.
CREATE TABLE IF NOT EXISTS voice_catalog (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    provider text NOT NULL,
    provider_voice_id text NOT NULL,
    display_name text NOT NULL,
    languages text[] NOT NULL DEFAULT '{}',
    labels jsonb NOT NULL DEFAULT '{}'::jsonb,
    preview_url text,
    is_curated boolean NOT NULL DEFAULT false,
    is_available boolean NOT NULL DEFAULT true,
    synced_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (provider, provider_voice_id)
);

CREATE INDEX IF NOT EXISTS idx_voice_catalog_selectable
    ON voice_catalog (provider, display_name) WHERE is_curated AND is_available;
CREATE INDEX IF NOT EXISTS idx_voice_catalog_languages
    ON voice_catalog USING gin (languages);

ALTER TABLE voice_catalog ENABLE ROW LEVEL SECURITY;
ALTER TABLE voice_catalog FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS voice_catalog_control ON voice_catalog;
CREATE POLICY voice_catalog_control ON voice_catalog FOR ALL TO robotelos_control
    USING (true) WITH CHECK (true);
DROP POLICY IF EXISTS voice_catalog_app_read ON voice_catalog;
CREATE POLICY voice_catalog_app_read ON voice_catalog FOR SELECT TO robotelos_app
    USING (is_curated AND is_available);

GRANT SELECT ON voice_catalog TO robotelos_app;
GRANT SELECT, INSERT, UPDATE ON voice_catalog TO robotelos_control;
