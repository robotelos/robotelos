// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { describe, expect, it } from 'vitest';

import { getSafeRedirectPath, isSafeRedirectPath } from './safe-redirect-path';

describe('safe redirect path', () => {
  it('accepts a path of this application', () => {
    expect(isSafeRedirectPath('/workspace/a/members')).toBe(true);
    expect(isSafeRedirectPath('/join?token=abc')).toBe(true);
  });

  it('refuses everything that leaves it', () => {
    for (const path of ['', 'workspace', '//evil.example', 'https://evil.example', '/a://b', '/a\\b']) {
      expect(isSafeRedirectPath(path)).toBe(false);
    }
  });

  it('refuses control characters and whitespace anywhere, which browsers strip or fold', () => {
    for (const path of [
      '/\t/evil.com',
      '/\n/evil.com',
      '/\r/evil.com',
      '/a\u0000b',
      '/a\u001fb',
      '/a\u007fb',
      '/a b',
      ' /ok',
      '/ok ',
      '\t/ok',
      '/\u00a0/evil.com',
      '/\u2028x',
    ]) {
      expect(isSafeRedirectPath(path), JSON.stringify(path)).toBe(false);
    }
  });

  it('refuses scheme, backslash, double slash and their encoded variants', () => {
    for (const path of [
      '/\\evil.com',
      '/\\/evil.com',
      '//',
      '///evil.com',
      'javascript:alert(1)',
      '/javascript:alert(1)',
      'data:text/html,x',
      '%2f%2fevil.com',
      '/%2f%2fevil.com',
      '/%2F/evil.com',
      '/%5cevil.com',
      '/%5Cevil.com',
      '/%09/evil.com',
      '/%0a/evil.com',
      '/%00',
      '/%E0%A4%A',
    ]) {
      expect(isSafeRedirectPath(path), path).toBe(false);
    }
  });

  it('refuses input that is not a string', () => {
    for (const value of [undefined, null, 42, {}, ['/ok']]) {
      expect(isSafeRedirectPath(value as unknown as string)).toBe(false);
    }
  });

  it('still accepts query strings, fragments and encoded text inside a path', () => {
    expect(isSafeRedirectPath('/a/b?next=%2Fx&y=1#frag')).toBe(true);
    expect(isSafeRedirectPath('/a%20b')).toBe(true);
  });

  it('falls back when the path is missing or unsafe', () => {
    expect(getSafeRedirectPath(undefined, '/x')).toBe('/x');
    expect(getSafeRedirectPath('//evil.example', '/x')).toBe('/x');
    expect(getSafeRedirectPath('/\t/evil.com', '/x')).toBe('/x');
    expect(getSafeRedirectPath('/ok', '/x')).toBe('/ok');
  });
});
