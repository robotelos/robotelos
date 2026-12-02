// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { describe, expect, it } from 'vitest';
import { z } from 'zod';

import { type ActionRefusal, actionRefusal, isActionRefusal, refusalFromZodError } from './action-refusal';

const overTheWire = <T>(value: T): T => JSON.parse(JSON.stringify(value)) as T;

describe('actionRefusal', () => {
  it('marks the detail as not ok and keeps the code, the message, the fields and the data', () => {
    const refusal = actionRefusal({
      code: 'in_use',
      message: 'Two agents still use this server.',
      fields: { name: 'Already taken.' },
      data: { agents: ['billing', 'support'] },
    });
    expect(refusal).toEqual({
      ok: false,
      code: 'in_use',
      message: 'Two agents still use this server.',
      fields: { name: 'Already taken.' },
      data: { agents: ['billing', 'support'] },
    });
  });

  it('adds nothing a caller did not give', () => {
    expect(Object.keys(actionRefusal({ code: 'prompt_required', message: 'Choose a prompt.' })).sort()).toEqual(['code', 'message', 'ok']);
  });
});

describe('isActionRefusal', () => {
  it('recognises a refusal, also after it crossed from the server action to the browser', () => {
    const refusal = actionRefusal({ code: 'prompt_required', message: 'Choose a prompt.', fields: { prompt: 'Choose a prompt.' } });
    expect(isActionRefusal(refusal)).toBe(true);
    expect(isActionRefusal(overTheWire(refusal))).toBe(true);
  });

  it('narrows the result of an action, so the success branch keeps its own shape', () => {
    const result = { success: true as const, agentId: 'a-1' } as { success: true; agentId: string } | ActionRefusal;
    if (isActionRefusal(result)) throw new Error('a success is not a refusal');
    expect(result.agentId).toBe('a-1');
  });

  it.each([
    ['a success', { success: true, agentId: 'a-1' }],
    ['a failure in another shape', { success: false, code: 'agent_invalid', message: 'invalid' }],
    ['a report that is not ok but has no code', { ok: false, message: 'The server did not answer.' }],
    ['an ok answer with a code and a message', { ok: true, code: 'x', message: 'y' }],
    ['a code that is not text', { ok: false, code: 9, message: 'y' }],
    ['a message that is not text', { ok: false, code: 'x', message: null }],
    ['an error', new Error('boom')],
    ['a list', [{ ok: false, code: 'x', message: 'y' }]],
    ['text', 'refused'],
    ['null', null],
    ['nothing', undefined],
  ])('does not take %s for a refusal', (_, value) => {
    expect(isActionRefusal(value)).toBe(false);
  });
});

describe('refusalFromZodError', () => {
  const schema = z.object({
    name: z.string().min(1, 'Name is required').max(5, 'Name is too long'),
    api_key: z.string().min(1),
    url: z.string().url('Enter a full address, with https://'),
    timeout: z.number(),
    auth: z.object({ username: z.string() }),
    examples: z.array(z.string().min(1)),
  });

  function refuse(input: unknown, from: z.ZodType = schema) {
    const parsed = from.safeParse(input);
    if (parsed.success) throw new Error('the input was meant to be invalid');
    return refusalFromZodError(parsed.error);
  }

  const valid = { name: 'crm', api_key: 'k', url: 'https://example.test', timeout: 5, auth: { username: 'u' }, examples: ['one'] };

  it('is a refusal with one code and one sentence for the whole form', () => {
    const refusal = refuse({ ...valid, name: '' });
    expect(isActionRefusal(refusal)).toBe(true);
    expect(refusal.code).toBe('input_invalid');
    expect(refusal.message).toBe('Some required fields are missing or invalid.');
  });

  it('names each field that failed and no other', () => {
    expect(refuse({ ...valid, name: '', url: 'crm' }).fields).toEqual({ name: 'Name is required', url: 'Enter a full address, with https://' });
  });

  it('keeps the message the schema wrote for the field', () => {
    expect(refuse({ ...valid, name: 'far too long' }).fields).toEqual({ name: 'Name is too long' });
  });

  it('says "Required." for an empty or a missing value the schema has no message for', () => {
    const { timeout: _timeout, ...withoutTimeout } = valid;
    expect(refuse({ ...withoutTimeout, api_key: '' }).fields).toEqual({ api_key: 'Required.', timeout: 'Required.' });
    expect(refuse({ ...valid, timeout: null }).fields).toEqual({ timeout: 'Required.' });
  });

  it('keeps what zod says about a value that is there but wrong', () => {
    expect(refuse({ ...valid, timeout: 'soon' }).fields).toEqual({ timeout: 'Invalid input: expected number, received string' });
  });

  it('names a nested field by its path, as a form registers it', () => {
    expect(refuse({ ...valid, auth: {}, examples: ['one', ''] }).fields).toEqual({ 'auth.username': 'Required.', 'examples.1': 'Required.' });
  });

  it('keeps the first reason when a field fails more than one check', () => {
    const strict = z.object({ slug: z.string().regex(/^[a-z]+$/, 'Lower-case letters only').min(8, 'At least 8 characters') });
    expect(refuse({ slug: 'AB' }, strict).fields).toEqual({ slug: 'Lower-case letters only' });
  });

  it('says a reason that belongs to no field as the sentence for the whole form', () => {
    const pair = z.object({ a: z.string(), b: z.string() }).refine((value) => value.a !== value.b, 'The two must differ');
    const refusal = refuse({ a: 'x', b: 'x' }, pair);
    expect(refusal.fields).toEqual({});
    expect(refusal.message).toBe('The two must differ');
    expect(refusal.code).toBe('input_invalid');
  });
});
