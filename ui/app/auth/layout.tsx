// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { AppLogo } from "~/components/app-logo";
import { AuthLayoutShell } from "~/components/auth/auth-layout-shell";
import { RootProviders } from "~/components/root-providers";
import { createI18nServerInstance } from "~/lib/i18n/i18n.server";
import { getRootTheme } from "~/lib/root-theme";

// Frame around the sign-in: the logo above a single centred card. Language and theme come from the root providers
// (dark by default).
export default async function AuthLayout({ children }: React.PropsWithChildren) {
  const [{ language }, theme] = await Promise.all([createI18nServerInstance(), getRootTheme()]);

  return (
    <RootProviders lang={language} theme={theme}>
      <AuthLayoutShell Logo={AppLogo}>{children}</AuthLayoutShell>
    </RootProviders>
  );
}
