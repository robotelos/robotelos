// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { describe, expect, it } from 'vitest';

import { createLogger, getLogger } from './logger';

function capture(level?: string) {
  const lines: Record<string, unknown>[] = [];
  const logger = createLogger({ level, destination: { write: (line: string) => void lines.push(JSON.parse(line)) } });
  return { logger, lines };
}

describe('the logger', () => {
  it('writes one JSON line with the message and what was passed with it', () => {
    const { logger, lines } = capture();
    logger.warn({ agentId: 'a-1' }, 'Failed to load agents for the switcher');
    expect(lines).toHaveLength(1);
    expect(lines[0]).toMatchObject({ level: 'warn', msg: 'Failed to load agents for the switcher', agentId: 'a-1' });
    expect(typeof lines[0]!.time).toBe('number');
  });

  it('keeps the message and the stack of an error passed as `error`', () => {
    const { logger, lines } = capture();
    logger.error({ error: new TypeError('fetch failed') }, 'Failed to load agents for the switcher');
    expect(lines[0]).toMatchObject({ level: 'error', error: { type: 'TypeError', message: 'fetch failed' } });
    expect((lines[0]!.error as { stack: string }).stack).toContain('TypeError: fetch failed');
  });

  it('leaves out what is below its level: debug by default, more when the level says so', () => {
    const quiet = capture();
    quiet.logger.debug('detail');
    quiet.logger.info('started');
    expect(quiet.lines.map((line) => line.msg)).toEqual(['started']);

    const errorsOnly = capture('error');
    errorsOnly.logger.warn('slow');
    errorsOnly.logger.error('down');
    expect(errorsOnly.lines.map((line) => line.msg)).toEqual(['down']);
  });

  it('is one logger for the whole process', () => {
    expect(getLogger()).toBe(getLogger());
  });
});
