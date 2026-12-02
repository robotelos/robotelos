-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- Persona schema extension: traits and a speech block, an unspecified tone, knowledge level and emotional state
-- (the empty string), and German. Additive: no row changes.

ALTER TABLE personas ALTER COLUMN tone SET DEFAULT '';
ALTER TABLE personas ALTER COLUMN knowledge_level SET DEFAULT '';
ALTER TABLE personas ALTER COLUMN emotional_state SET DEFAULT '';
ALTER TABLE personas ADD COLUMN IF NOT EXISTS traits text[] NOT NULL DEFAULT '{}';
ALTER TABLE personas ADD COLUMN IF NOT EXISTS speech jsonb NOT NULL DEFAULT '{}';

ALTER TABLE personas DROP CONSTRAINT IF EXISTS personas_tone_valid;
ALTER TABLE personas ADD CONSTRAINT personas_tone_valid CHECK (tone IN ('', 'Aggressive', 'Professional', 'Polite', 'Direct'));
ALTER TABLE personas DROP CONSTRAINT IF EXISTS personas_knowledge_level_valid;
ALTER TABLE personas ADD CONSTRAINT personas_knowledge_level_valid CHECK (knowledge_level IN ('', 'Beginner', 'Intermediate', 'Expert'));
ALTER TABLE personas DROP CONSTRAINT IF EXISTS personas_emotional_state_valid;
ALTER TABLE personas ADD CONSTRAINT personas_emotional_state_valid CHECK (emotional_state IN ('', 'Frustrated', 'Neutral', 'Confused', 'Impatient'));
ALTER TABLE personas DROP CONSTRAINT IF EXISTS personas_language_valid;
ALTER TABLE personas ADD CONSTRAINT personas_language_valid CHECK (language IN ('English', 'German'));
ALTER TABLE personas DROP CONSTRAINT IF EXISTS personas_speech_object;
ALTER TABLE personas ADD CONSTRAINT personas_speech_object CHECK (jsonb_typeof(speech) = 'object');
