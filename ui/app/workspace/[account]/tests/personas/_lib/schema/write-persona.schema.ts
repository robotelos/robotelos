import { z } from 'zod';

// Enum values from DB (keep in sync with personas.sql)
export const PersonaLanguageSchema = z.enum(['English', 'German']);
export const PersonaToneSchema = z.enum([
  'Aggressive',
  'Professional',
  'Polite',
  'Direct',
]);
export const PersonaKnowledgeLevelSchema = z.enum([
  'Beginner',
  'Intermediate',
  'Expert',
]);
export const PersonaEmotionalStateSchema = z.enum([
  'Frustrated',
  'Neutral',
  'Confused',
  'Impatient',
]);

// The bounds are those of PersonaSpec in test_fixtures.proto. The server counts characters, not UTF-16 units.
// Messages are i18n keys, as translateFormError expects them.
const text = (max: 64 | 120 | 200 | 2000) =>
  z.string().refine((value) => [...value].length <= max, `personas:errorMax${max}`);
const list = z.array(text(200)).max(64, 'personas:errorMaxEntries');

export const PersonaSpeechSchema = z.object({
  style: text(64).optional(),
  fillers: list.optional(),
  self_corrections: list.optional(),
  // null is an emptied input: unset.
  pause_ms: z
    .number()
    .int('personas:errorPauseWhole')
    .min(0, 'personas:errorPauseRange')
    .max(10000, 'personas:errorPauseRange')
    .nullable()
    .optional(),
  rate: z.number().min(0, 'personas:errorRateRange').max(1, 'personas:errorRateRange').nullable().optional(),
});

export const PersonaSchema = z.object({
  name: text(120).pipe(z.string().refine((value) => value.trim() !== '', 'personas:errorNameRequired')),
  description: text(2000).nullable().optional(),
  scope: z.enum(['team', 'personal']).optional(),
  language: PersonaLanguageSchema,
  // '' means unspecified.
  tone: z.union([PersonaToneSchema, z.literal('')]),
  knowledge_level: z.union([PersonaKnowledgeLevelSchema, z.literal('')]),
  emotional_state: z.union([PersonaEmotionalStateSchema, z.literal('')]),
  behavior_modifiers: list.optional(),
  tts_voice: text(200).nullable().optional(),
  spoken_language: text(64).nullable().optional(),
  traits: list.optional(),
  speech: PersonaSpeechSchema.nullable().optional(),
});

// Types for use in forms and DB
export type PersonaLanguage = z.infer<typeof PersonaLanguageSchema>;
export type PersonaTone = z.infer<typeof PersonaToneSchema>;
export type PersonaKnowledgeLevel = z.infer<typeof PersonaKnowledgeLevelSchema>;
export type PersonaEmotionalState = z.infer<typeof PersonaEmotionalStateSchema>;

// UI options for dropdowns
export const personaLanguageOptions = PersonaLanguageSchema.options;
export const personaToneOptions = PersonaToneSchema.options;
export const personaKnowledgeLevelOptions = PersonaKnowledgeLevelSchema.options;
export const personaEmotionalStateOptions = PersonaEmotionalStateSchema.options;
