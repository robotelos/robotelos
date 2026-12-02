// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

"use client";

import { useMemo } from "react";

import { ThemeProvider } from "next-themes";

import { I18nProvider } from "~/lib/i18n/provider";

import { i18nResolver } from "~/lib/i18n/i18n.resolver";
import { getI18nSettings } from "~/lib/i18n/i18n.settings";

import { ReactQueryProvider } from "./react-query-provider";

/**
 * The providers the pages expect: translations and the theme. There is no Supabase auth, analytics or
 * monitoring provider: the pages talk to the Control API
 * through server components and actions. React-query stays: the members and settings pages read through it.
 */
export function RootProviders({
  lang,
  theme = process.env.NEXT_PUBLIC_DEFAULT_THEME_MODE ?? 'dark',
  children,
}: React.PropsWithChildren<{ lang?: string; theme?: string }>) {
  const settings = useMemo(() => getI18nSettings(lang), [lang]);
  return (
    <I18nProvider settings={settings} resolver={i18nResolver}>
      <ThemeProvider attribute="class" enableSystem disableTransitionOnChange defaultTheme={theme} enableColorScheme={false}>
        <ReactQueryProvider>{children}</ReactQueryProvider>
      </ThemeProvider>
    </I18nProvider>
  );
}
