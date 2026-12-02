// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import 'server-only';

import { cookies } from 'next/headers';
import { z } from 'zod';

type ThemeMode = 'light' | 'dark' | 'system';

const themeSchema = z.enum(['light', 'dark', 'system']);

const lastResortMode: ThemeMode = 'dark';

/**
 * Theme the root layout renders with: the `theme` cookie first, then the
 * NEXT_PUBLIC_DEFAULT_THEME_MODE setting, then dark.
 */
export async function getRootTheme(): Promise<ThemeMode> {
  const jar = await cookies();

  const fromCookie = themeSchema.safeParse(jar.get('theme')?.value);
  if (fromCookie.success) return fromCookie.data;

  const fromEnv = themeSchema.safeParse(process.env.NEXT_PUBLIC_DEFAULT_THEME_MODE);
  return fromEnv.success ? fromEnv.data : lastResortMode;
}
