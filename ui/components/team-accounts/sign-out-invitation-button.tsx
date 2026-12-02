'use client';

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import {
  Button,
} from '~/components/ui/button';
import {
  Trans,
} from '~/components/app/trans';

import {
  getSafeRedirectPath,
} from '~/lib/safe-redirect-path';

// The sign-out of the control plane is a form post to
// /auth/logout (the Origin of the page is what it checks) that returns to `next`.
export function SignOutInvitationButton(props: { nextPath: string }) {
  return (
    <form action="/auth/logout" method="post" className="flex flex-col">
      <input type="hidden" name="next" value={getSafeRedirectPath(props.nextPath, '/')} />
      <Button type="submit" variant="ghost">
        <Trans i18nKey="teams:signInWithDifferentAccount" />
      </Button>
    </form>
  );
}
