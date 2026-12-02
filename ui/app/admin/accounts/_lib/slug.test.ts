// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { describe, expect, it } from 'vitest';

import { slugOf } from './slug';

describe('slugOf', () => {
  it('joins the words of a Latin name with hyphens', () => {
    expect(slugOf('Acme GmbH')).toBe('acme-gmbh');
  });

  it('drops accents and symbols', () => {
    expect(slugOf('  Café Münch & Söhne! ')).toBe('cafe-munch-sohne');
  });

  it('gives nothing for a name without Latin letters', () => {
    expect(slugOf('株式会社')).toBe('');
  });

  it('keeps within fifty characters and does not end with a hyphen', () => {
    const slug = slugOf('a'.repeat(49) + ' b');
    expect(slug.length).toBeLessThanOrEqual(50);
    expect(slug.endsWith('-')).toBe(false);
  });
});
