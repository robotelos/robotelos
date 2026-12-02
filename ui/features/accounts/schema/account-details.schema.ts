// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import * as z from 'zod';

// The profile form: a single display name of 2 to 100 characters.
const displayName = z.string().max(100).min(2);

export const AccountDetailsSchema = z.object({ displayName });
