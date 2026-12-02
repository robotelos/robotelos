// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// The frame of the pages a person sees before the workspace (sign-in, invitation): the logo over one card, in the
// middle of the screen. Written for its one caller, app/auth/layout.tsx.
export function AuthLayoutShell({ Logo, children }: { Logo?: React.ComponentType; children: React.ReactNode }) {
  return (
    <div className="bg-muted/30 text-foreground flex min-h-svh flex-col items-center justify-center gap-8 p-4">
      {Logo ? <Logo /> : null}
      <main className="bg-background flex w-full max-w-sm flex-col gap-6 rounded-xl border p-6 shadow-sm sm:p-8">{children}</main>
    </div>
  );
}
