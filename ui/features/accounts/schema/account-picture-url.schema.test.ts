// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { describe, expect, it } from 'vitest';

import { AccountPictureUrlSchema } from './account-picture-url.schema';

describe('AccountPictureUrlSchema', () => {
  it('accepts empty string to clear the avatar', () => {
    expect(AccountPictureUrlSchema.parse({ pictureUrl: '' }).pictureUrl).toBe('');
  });

  it('accepts https URLs up to 1000 characters', () => {
    const url = 'https://cdn.example.test/' + 'a'.repeat(970);
    expect(AccountPictureUrlSchema.parse({ pictureUrl: url }).pictureUrl).toBe(url);
  });

  it('rejects http and invalid URLs', () => {
    expect(() => AccountPictureUrlSchema.parse({ pictureUrl: 'http://insecure.test/x.png' })).toThrow();
    expect(() => AccountPictureUrlSchema.parse({ pictureUrl: 'not-a-url' })).toThrow();
  });
});