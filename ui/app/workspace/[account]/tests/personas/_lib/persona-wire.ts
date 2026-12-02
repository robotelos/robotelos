// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

export type PersonaLanguage = 'English' | 'German';
// For the three below, '' means unspecified.
export type PersonaTone = '' | 'Aggressive' | 'Professional' | 'Polite' | 'Direct';
export type PersonaKnowledgeLevel = '' | 'Beginner' | 'Intermediate' | 'Expert';
export type PersonaEmotionalState = '' | 'Frustrated' | 'Neutral' | 'Confused' | 'Impatient';
export type PersonaScope = 'team' | 'personal';

/** The speech of the Control API. Zero or empty means unset. */
export interface PersonaSpeech {
  style?: string;
  fillers?: string[];
  selfCorrections?: string[];
  pauseMs?: number;
  rate?: number;
}

export interface PersonaRowSpeech {
  style: string;
  fillers: string[];
  self_corrections: string[];
  pause_ms: number;
  rate: number;
}

export interface ApiPersona {
  id: string;
  name: string;
  description?: string;
  scope?: PersonaScope;
  ownerUserId?: string;
  language?: PersonaLanguage;
  tone?: PersonaTone;
  knowledgeLevel?: PersonaKnowledgeLevel;
  emotionalState?: PersonaEmotionalState;
  behaviorModifiers?: string[];
  ttsVoice?: string;
  spokenLanguage?: string;
  traits?: string[];
  speech?: PersonaSpeech | null;
  version: number;
  createdAt?: string;
  updatedAt?: string;
}

export interface PersonaRow {
  id: string;
  name: string;
  description: string | null;
  scope: PersonaScope;
  owner_user_id: string | null;
  language: PersonaLanguage;
  tone: PersonaTone;
  knowledge_level: PersonaKnowledgeLevel;
  emotional_state: PersonaEmotionalState;
  behavior_modifiers: string[];
  tts_voice: string | null;
  spoken_language: string | null;
  traits: string[];
  speech: PersonaRowSpeech | null;
  version: number;
  /** Compatibility with the shared confirmation modal's version field. */
  agent_record_version: number;
  created_at: string;
  updated_at: string;
}

export interface PersonaSpec {
  name: string;
  description: string;
  /** '' creates a team persona and preserves the stored scope on update. */
  scope: PersonaScope | '';
  language: PersonaLanguage;
  tone: PersonaTone;
  knowledgeLevel: PersonaKnowledgeLevel;
  emotionalState: PersonaEmotionalState;
  behaviorModifiers: string[];
  ttsVoice?: string;
  spokenLanguage?: string;
  traits: string[];
  speech?: PersonaSpeech;
}

const toRowSpeech = (speech: PersonaSpeech): PersonaRowSpeech => ({
  style: speech.style ?? '',
  fillers: speech.fillers ?? [],
  self_corrections: speech.selfCorrections ?? [],
  pause_ms: speech.pauseMs ?? 0,
  rate: speech.rate ?? 0,
});

type FormSpeech = Partial<Omit<PersonaRowSpeech, 'pause_ms' | 'rate'>> & { pause_ms?: number | null; rate?: number | null };

/** Leaves out what is unset; a speech with nothing set is no speech. */
const toSpecSpeech = (speech: FormSpeech | null | undefined): PersonaSpeech | undefined => {
  const spec: PersonaSpeech = {};
  if (speech?.style) spec.style = speech.style;
  if (speech?.fillers?.length) spec.fillers = speech.fillers;
  if (speech?.self_corrections?.length) spec.selfCorrections = speech.self_corrections;
  if (speech?.pause_ms) spec.pauseMs = speech.pause_ms;
  if (speech?.rate) spec.rate = speech.rate;
  return Object.keys(spec).length > 0 ? spec : undefined;
};

export const toPersonaRow = (p: ApiPersona): PersonaRow => ({
  id: p.id,
  name: p.name,
  description: p.description ?? null,
  scope: p.scope ?? 'team',
  owner_user_id: p.ownerUserId ?? null,
  language: p.language ?? 'English',
  tone: p.tone ?? '',
  knowledge_level: p.knowledgeLevel ?? '',
  emotional_state: p.emotionalState ?? '',
  behavior_modifiers: p.behaviorModifiers ?? [],
  tts_voice: p.ttsVoice ?? null,
  spoken_language: p.spokenLanguage ?? null,
  traits: p.traits ?? [],
  speech: p.speech ? toRowSpeech(p.speech) : null,
  version: p.version,
  agent_record_version: p.version,
  created_at: p.createdAt ?? '',
  updated_at: p.updatedAt ?? '',
});

export const toPersonaSpec = (value: {
  name: string;
  description?: string | null;
  scope?: PersonaScope;
  language: PersonaLanguage;
  tone: PersonaTone;
  knowledge_level: PersonaKnowledgeLevel;
  emotional_state: PersonaEmotionalState;
  behavior_modifiers?: string[];
  tts_voice?: string | null;
  spoken_language?: string | null;
  traits?: string[];
  speech?: FormSpeech | null;
}): PersonaSpec => ({
  name: value.name,
  description: value.description ?? '',
  scope: value.scope ?? '',
  language: value.language,
  tone: value.tone,
  knowledgeLevel: value.knowledge_level,
  emotionalState: value.emotional_state,
  behaviorModifiers: value.behavior_modifiers ?? [],
  ttsVoice: value.tts_voice ?? undefined,
  spokenLanguage: value.spoken_language ?? undefined,
  traits: value.traits ?? [],
  speech: toSpecSpeech(value.speech),
});
