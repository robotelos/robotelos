// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { describe, expect, it } from 'vitest';

import { deletePersonalAccountSchema } from './delete-personal-account.schema';

describe('deletePersonalAccountSchema', () => {
  const email = 'Alex@Example.Test';

  it('requires confirm email to match the signed-in user (case-insensitive)', () => {
    const schema = deletePersonalAccountSchema(email);
    expect(schema.parse({ confirmEmail: 'alex@example.test' }).confirmEmail).toBe('alex@example.test');
    expect(() => schema.parse({ confirmEmail: 'other@example.test' })).toThrow();
  });
});