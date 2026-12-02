// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { z } from 'zod';

export function deletePersonalAccountSchema(email: string) {
  return z.object({
    confirmEmail: z
      .string()
      .min(3)
      .max(320)
      .refine((value) => value.trim().toLowerCase() === email.trim().toLowerCase(), {
        message: 'email mismatch',
      }),
  });
}