// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { readFileSync } from 'node:fs';

import { describe, expect, it } from 'vitest';

import {
  type NewRows,
  UNSPECIFIED,
  dropNewBlankRows,
  emptyPersonaValues,
  fromSelectValue,
  markAdded,
  markRemoved,
  toPersonaFormValues,
  toSelectValue,
} from './persona-form';
import { toPersonaRow, toPersonaSpec } from './persona-wire';
import { PersonaSchema } from './schema/write-persona.schema';

describe('persona form values', () => {
  it("maps unspecified '' to a sentinel the select accepts, and back", () => {
    expect(UNSPECIFIED).not.toBe('');
    expect(toSelectValue('')).toBe(UNSPECIFIED);
    expect(fromSelectValue(UNSPECIFIED)).toBe('');
    expect(toSelectValue('Direct')).toBe('Direct');
    expect(fromSelectValue('Direct')).toBe('Direct');
  });

  it('starts a new persona as a team persona with nothing specified, and that is valid with a name', () => {
    expect(emptyPersonaValues()).toMatchObject({ scope: 'team', language: 'English', tone: '', knowledge_level: '', emotional_state: '' });
    expect(PersonaSchema.safeParse({ ...emptyPersonaValues(), name: 'n' }).success).toBe(true);
  });

  it('shows an unset speech number as empty, not as 0, and saves it as unset', () => {
    const values = toPersonaFormValues(toPersonaRow({ id: 'p', name: 'n', speech: { style: 's' }, version: 1 }));
    expect(values.speech).toMatchObject({ style: 's', pause_ms: null, rate: null });
    expect(toPersonaSpec(PersonaSchema.parse(values)).speech).toEqual({ style: 's' });
  });

  it('drops the blank rows added in this session, which on create are all of them', () => {
    const newRows: NewRows = {};
    markAdded(newRows, 'traits', 0);
    markAdded(newRows, 'traits', 1);
    markAdded(newRows, 'behavior_modifiers', 0);
    markAdded(newRows, 'speech.fillers', 0);
    markAdded(newRows, 'speech.fillers', 1);
    const values = dropNewBlankRows(
      { ...emptyPersonaValues(), name: 'n', traits: ['a', ' '], behavior_modifiers: [''], speech: { fillers: ['um', ''] } },
      newRows,
    );
    const spec = toPersonaSpec(PersonaSchema.parse(values));
    expect(spec.traits).toEqual(['a']);
    expect(spec.behaviorModifiers).toEqual([]);
    expect(spec.speech).toEqual({ fillers: ['um'] });
  });

  it('keeps stored blank entries exactly where they are, wherever that is', () => {
    const stored = toPersonaRow({
      id: 'p',
      name: 'n',
      behaviorModifiers: ['a', '', 'b'],
      traits: [' ', 'c', ''],
      speech: { fillers: ['', 'um'], selfCorrections: ['  '] },
      version: 1,
    });
    const spec = toPersonaSpec(PersonaSchema.parse(dropNewBlankRows(toPersonaFormValues(stored), {})));
    expect(spec.behaviorModifiers).toEqual(['a', '', 'b']);
    expect(spec.traits).toEqual([' ', 'c', '']);
    expect(spec.speech).toEqual({ fillers: ['', 'um'], selfCorrections: ['  '] });
  });

  it('follows a new row to its place when a row before it is removed', () => {
    const newRows: NewRows = {};
    markAdded(newRows, 'traits', 2); // stored: ['x', ''], then one added
    markRemoved(newRows, 'traits', 0);
    expect(dropNewBlankRows({ ...emptyPersonaValues(), traits: ['', ''] }, newRows).traits).toEqual(['']);
  });

  it('refuses a name of only spaces', () => {
    const result = PersonaSchema.safeParse({ ...emptyPersonaValues(), name: '   ' });
    expect(result.error?.issues.map((issue) => issue.message)).toEqual(['personas:errorNameRequired']);
  });
});

describe('persona translations', () => {
  const load = (language: string) =>
    JSON.parse(readFileSync(new URL(`../../../../../../public/locales/${language}/personas.json`, import.meta.url), 'utf8')) as Record<
      string,
      unknown
    >;
  const used = [
    'personaCreated', 'personaUpdated', 'createPersonaError', 'updatePersonaError', 'basicInformation', 'characteristics',
    'voiceAndSpeech', 'scopeLabel', 'scopeTeam', 'scopePersonal', 'scopeFixed', 'unspecified', 'languageEnglish', 'languageGerman', 'traitsLabel',
    'ttsVoiceLabel', 'spokenLanguageLabel', 'speechStyleLabel', 'fillersLabel', 'selfCorrectionsLabel', 'pauseMsLabel', 'rateLabel',
    'addEntry', 'removeEntry', 'suggestions', 'created_at', 'updated_at',
    'scopeAll', 'behaviorModifierFilter', 'sortDefault', 'sortNameAsc', 'sortNameDesc', 'sortToneAsc', 'sortToneDesc', 'sortScopeAsc',
    'sortScopeDesc', 'sortCreatedAsc', 'sortCreatedDesc', 'sortUpdatedAsc', 'sortUpdatedDesc', 'versionConflict', 'overwriteAnyway',
    'deleteConflict', 'deleteConflictConsequence', 'deleteAnywayButton',
  ];

  it.each(['en', 'de'])('%s has every key of the form', (language) => {
    const keys = Object.keys(load(language));
    expect(used.filter((key) => !keys.includes(key))).toEqual([]);
  });

  it('has a key in en and de for every message of the schema', () => {
    const long = (length: number) => 'x'.repeat(length);
    const entries = [long(201)];
    const many = Array.from({ length: 65 }, () => 'x');
    const invalid = [
      { name: '  ' },
      { name: long(121), description: long(2001), tts_voice: long(201), spoken_language: long(65) },
      { traits: entries, behavior_modifiers: many, speech: { style: long(65), fillers: entries, self_corrections: many } },
      { speech: { pause_ms: -1, rate: -0.1 } },
      { speech: { pause_ms: 10001, rate: 1.1 } },
      { speech: { pause_ms: 1.5 } },
    ];
    const messages = invalid.flatMap((values) => {
      const result = PersonaSchema.safeParse({ ...emptyPersonaValues(), name: 'n', ...values });
      expect(result.success).toBe(false);
      return result.error!.issues.map((issue) => issue.message);
    });
    for (const language of ['en', 'de']) {
      const keys = Object.keys(load(language)).map((key) => `personas:${key}`);
      expect(messages.filter((message) => !keys.includes(message))).toEqual([]);
    }
  });

  it('translates the description into German', () => {
    expect(load('de').description).toBe('Beschreibung');
  });
});
