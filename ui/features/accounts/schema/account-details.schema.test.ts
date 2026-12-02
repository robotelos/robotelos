// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { describe, expect, it } from 'vitest';

import { AccountDetailsSchema } from './account-details.schema';

describe('AccountDetailsSchema', () => {
  it('accepts display names of 2 to 100 characters', () => {
    expect(AccountDetailsSchema.safeParse({ displayName: 'Al' }).success).toBe(true);
    expect(AccountDetailsSchema.safeParse({ displayName: 'x'.repeat(100) }).success).toBe(true);
  });
  it('rejects shorter, longer and missing names', () => {
    expect(AccountDetailsSchema.safeParse({ displayName: 'A' }).success).toBe(false);
    expect(AccountDetailsSchema.safeParse({ displayName: 'x'.repeat(101) }).success).toBe(false);
    expect(AccountDetailsSchema.safeParse({}).success).toBe(false);
  });
});
