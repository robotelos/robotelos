// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import type { ReactNode } from 'react';

import type { Metadata } from 'next';

import { getRootTheme } from '~/lib/root-theme';
import { cn } from '~/lib/utils';
import { robotelosVersion } from '~/lib/version';

// Order matters: the shared theme first, then the rules of this app.
import '../styles/globals.css';
import './globals.css';

export const metadata: Metadata = {
  title: 'Robotelos',
  description: 'Your agent workspace',
  icons: { icon: '/favicon.svg' },
  // <meta name="robotelos-version">: the version the image was built for (lib/version.ts).
  other: { 'robotelos-version': robotelosVersion },
};

type RootLayoutProps = Readonly<{ children: ReactNode }>;

/**
 * Root document. The theme class is set on the server from the stored choice,
 * so the first paint already has the right colours; "system" sets no class
 * and the client theme provider resolves it.
 */
export default async function RootLayout({ children }: RootLayoutProps) {
  const mode = await getRootTheme();

  const htmlClass = cn(
    'min-h-screen bg-background antialiased md:overscroll-y-none',
    mode === 'dark' && 'dark',
    mode === 'light' && 'light',
  );

  return (
    <html lang="en" className={htmlClass} suppressHydrationWarning>
      <body className="bg-background text-foreground min-h-screen">{children}</body>
    </html>
  );
}
