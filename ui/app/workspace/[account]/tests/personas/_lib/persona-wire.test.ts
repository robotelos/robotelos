// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { describe, expect, it } from 'vitest';

import { toPersonaRow, toPersonaSpec, type ApiPersona } from './persona-wire';
import { UpdatePersonaSchema } from './schema/update-persona.schema';
import { PersonaSchema } from './schema/write-persona.schema';

const full: ApiPersona = {
  id: 'p1',
  name: 'Caller',
  description: 'd',
  scope: 'personal',
  ownerUserId: 'u1',
  language: 'German',
  tone: 'Direct',
  knowledgeLevel: 'Expert',
  emotionalState: 'Neutral',
  behaviorModifiers: ['typos'],
  ttsVoice: 'voice-a',
  spokenLanguage: 'de-DE',
  traits: ['impatient with menus'],
  speech: { style: 'casual', fillers: ['um'], selfCorrections: ['I mean'], pauseMs: 250, rate: 0.5 },
  version: 3,
};

const update = (api: ApiPersona) => toPersonaSpec(UpdatePersonaSchema.parse(toPersonaRow(api)));

const valid = { name: 'n', language: 'English', tone: '', knowledge_level: '', emotional_state: '' };

describe('persona wire', () => {
  it('maps traits and speech into the row', () => {
    expect(toPersonaRow(full)).toMatchObject({
      language: 'German',
      traits: ['impatient with menus'],
      speech: { style: 'casual', fillers: ['um'], self_corrections: ['I mean'], pause_ms: 250, rate: 0.5 },
      tts_voice: 'voice-a',
      spoken_language: 'de-DE',
    });
  });

  it('maps null speech and omitted values to empty ones', () => {
    const row = toPersonaRow({ id: 'p', name: 'n', speech: null, version: 1 });
    expect(row).toMatchObject({ tone: '', knowledge_level: '', emotional_state: '', traits: [], speech: null });
    const spec = toPersonaSpec(row);
    expect(spec).toMatchObject({ tone: '', knowledgeLevel: '', emotionalState: '', traits: [] });
    expect(spec.speech).toBeUndefined();
  });

  it('fills the fields a partial speech leaves out', () => {
    expect(toPersonaRow({ ...full, speech: { style: 'x' } }).speech).toEqual({
      style: 'x', fillers: [], self_corrections: [], pause_ms: 0, rate: 0,
    });
  });

  it('keeps everything from the loaded row through the schema to the spec, scope included', () => {
    expect(update(full)).toEqual({
      name: 'Caller',
      description: 'd',
      scope: 'personal',
      language: 'German',
      tone: 'Direct',
      knowledgeLevel: 'Expert',
      emotionalState: 'Neutral',
      behaviorModifiers: ['typos'],
      ttsVoice: 'voice-a',
      spokenLanguage: 'de-DE',
      traits: ['impatient with menus'],
      speech: { style: 'casual', fillers: ['um'], selfCorrections: ['I mean'], pauseMs: 250, rate: 0.5 },
    });
  });

  it('keeps empty enums through the schema', () => {
    expect(update({ ...full, tone: '', knowledgeLevel: '', emotionalState: '' })).toMatchObject({
      tone: '', knowledgeLevel: '', emotionalState: '',
    });
  });

  it('treats zero pause and rate as unset, and an all-empty speech as no speech', () => {
    expect(update({ ...full, speech: { style: 'x', pauseMs: 0, rate: 0 } }).speech).toEqual({ style: 'x' });
    expect(update({ ...full, speech: { style: '', fillers: [], selfCorrections: [], pauseMs: 0, rate: 0 } }).speech).toBeUndefined();
  });

  it('sends a cleared voice and spoken language cleared', () => {
    const spec = toPersonaSpec(UpdatePersonaSchema.parse({ ...toPersonaRow(full), tts_voice: '', spoken_language: '' }));
    expect(spec.ttsVoice).toBe('');
    expect(spec.spokenLanguage).toBe('');
  });

  it('leaves a missing scope empty, so an update preserves the stored one', () => {
    expect(toPersonaSpec(PersonaSchema.parse(valid)).scope).toBe('');
  });
});

describe('persona schema bounds', () => {
  const ok = (extra: object) => PersonaSchema.safeParse({ ...valid, ...extra }).success;
  const items = (count: number, length = 1) => Array.from({ length: count }, () => 'x'.repeat(length));

  it.each(['traits', 'behavior_modifiers'])('bounds %s', (field) => {
    expect(ok({ [field]: items(64, 200) })).toBe(true);
    expect(ok({ [field]: items(65) })).toBe(false);
    expect(ok({ [field]: items(1, 201) })).toBe(false);
  });

  it.each(['fillers', 'self_corrections'])('bounds speech.%s', (field) => {
    expect(ok({ speech: { [field]: items(64, 200) } })).toBe(true);
    expect(ok({ speech: { [field]: items(65) } })).toBe(false);
    expect(ok({ speech: { [field]: items(1, 201) } })).toBe(false);
  });

  it.each([
    ['name', 120], ['description', 2000], ['tts_voice', 200], ['spoken_language', 64],
  ] as const)('bounds %s at %i characters', (field, max) => {
    expect(ok({ [field]: 'x'.repeat(max) })).toBe(true);
    expect(ok({ [field]: 'x'.repeat(max + 1) })).toBe(false);
  });

  it('bounds speech.style, counting characters as the server does and not UTF-16 units', () => {
    expect(ok({ speech: { style: '\u{1F600}'.repeat(64) } })).toBe(true);
    expect(ok({ speech: { style: '\u{1F600}'.repeat(65) } })).toBe(false);
  });

  it('bounds pause and rate', () => {
    expect(ok({ speech: { pause_ms: 10000, rate: 1 } })).toBe(true);
    for (const speech of [{ pause_ms: -1 }, { pause_ms: 10001 }, { pause_ms: 1.5 }, { rate: -0.1 }, { rate: 1.1 }]) {
      expect(ok({ speech })).toBe(false);
    }
  });

  it('accepts German and refuses an unknown language or tone', () => {
    expect(ok({ language: 'German' })).toBe(true);
    expect(ok({ language: 'French' })).toBe(false);
    expect(ok({ tone: 'Rude' })).toBe(false);
  });
});
