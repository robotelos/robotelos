'use client';

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import {
  Alert,
  AlertDescription,
} from '~/components/ui/alert';
import {
  Trans,
} from '~/components/app/trans';

/** Email, password, MFA and linked providers — step 3 (Keycloak), not Supabase. */
export function IdentitySettingsPlaceholder() {
  return (
    <Alert>
      <AlertDescription>
        <Trans i18nKey={'account:managedByIdentityProvider'} />
      </AlertDescription>
    </Alert>
  );
}