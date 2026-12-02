// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import type { z } from 'zod';

import type { PersonaRow } from './persona-wire';
import type { PersonaSchema } from './schema/write-persona.schema';

/** What the create and the edit form hold. */
export type PersonaFormValues = z.input<typeof PersonaSchema>;

// Radix Select refuses value="", so the unspecified option carries this instead.
export const UNSPECIFIED = '__unspecified__';

export const toSelectValue = (value: string) => value || UNSPECIFIED;

export const fromSelectValue = (value: string) => (value === UNSPECIFIED ? '' : value);

export type ListName = 'traits' | 'behavior_modifiers' | 'speech.fillers' | 'speech.self_corrections';

/** Which rows of each list were added in this form session, by position. A position without true holds a stored entry. */
export type NewRows = Partial<Record<ListName, boolean[]>>;

export const markAdded = (rows: NewRows, name: ListName, index: number) => {
  (rows[name] ??= [])[index] = true;
};

export const markRemoved = (rows: NewRows, name: ListName, index: number) => {
  rows[name]?.splice(index, 1);
};

/** Drops the rows that were added and left blank. Stored entries are kept as they are, blank ones included. */
export function dropNewBlankRows<T extends PersonaFormValues>(values: T, rows: NewRows): T {
  const kept = (name: ListName, list: string[] | undefined) => list?.filter((entry, index) => !rows[name]?.[index] || entry.trim() !== '');
  return {
    ...values,
    traits: kept('traits', values.traits),
    behavior_modifiers: kept('behavior_modifiers', values.behavior_modifiers),
    speech: values.speech && {
      ...values.speech,
      fillers: kept('speech.fillers', values.speech.fillers),
      self_corrections: kept('speech.self_corrections', values.speech.self_corrections),
    },
  };
}

export const emptyPersonaValues = (): PersonaFormValues => ({
  name: '',
  description: '',
  scope: 'team',
  language: 'English',
  tone: '',
  knowledge_level: '',
  emotional_state: '',
  behavior_modifiers: [],
  tts_voice: '',
  spoken_language: '',
  traits: [],
  speech: { style: '', fillers: [], self_corrections: [], pause_ms: null, rate: null },
});

/** A stored persona as form values. A stored 0 pause or rate means unset, which the form shows as empty (null). */
export const toPersonaFormValues = (persona: PersonaRow): PersonaFormValues => ({
  name: persona.name,
  description: persona.description ?? '',
  scope: persona.scope,
  language: persona.language,
  tone: persona.tone,
  knowledge_level: persona.knowledge_level,
  emotional_state: persona.emotional_state,
  behavior_modifiers: persona.behavior_modifiers,
  tts_voice: persona.tts_voice ?? '',
  spoken_language: persona.spoken_language ?? '',
  traits: persona.traits,
  speech: {
    style: persona.speech?.style ?? '',
    fillers: persona.speech?.fillers ?? [],
    self_corrections: persona.speech?.self_corrections ?? [],
    pause_ms: persona.speech?.pause_ms || null,
    rate: persona.speech?.rate || null,
  },
});
