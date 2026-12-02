// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { z } from 'zod';

/** Empty string clears the avatar; otherwise must be a valid https URL up to 1000 chars. */
export const AccountPictureUrlSchema = z.object({
  pictureUrl: z
    .string()
    .max(1000)
    .refine((value) => value === '' || z.string().url().safeParse(value).success, {
      message: 'invalid url',
    })
    .refine((value) => value === '' || value.startsWith('https://'), {
      message: 'https required',
    }),
});