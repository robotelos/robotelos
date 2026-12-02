'use client';

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import {
  ExternalLink,
} from 'lucide-react';

import {
  Button,
} from '~/components/ui/button';
import {
  Input,
} from '~/components/ui/input';
import {
  Trans,
} from '~/components/app/trans';

import identityConfig from '~/config/identity.config';
import {
  useCurrentUser,
} from '~/features/accounts/hooks/use-current-user';

function IdPManageLink({ fragment }: { fragment?: string }) {
  const href = identityConfig.accountConsoleUrl
    ? `${identityConfig.accountConsoleUrl}${fragment ? `#${fragment}` : ''}`
    : null;

  if (!href) {
    return (
      <p className="text-muted-foreground text-sm" data-test="identity-idp-link-missing">
        <Trans i18nKey="account:identityProviderNotConfigured" />
      </p>
    );
  }

  return (
    <Button variant="outline" asChild data-test="identity-idp-manage-link">
      <a href={href} target="_blank" rel="noopener noreferrer">
        <Trans i18nKey="account:manageInIdentityProvider" />
        <ExternalLink className="ms-2 size-4" />
      </a>
    </Button>
  );
}

export function IdentityEmailReadOnly() {
  const user = useCurrentUser();

  if (user.isPending) {
    return null;
  }

  const email = user.data?.email ?? '';

  return (
    <div className="flex flex-col space-y-3">
      <div className="flex flex-col space-y-1">
        <label className="text-sm font-medium" htmlFor="account-email-readonly">
          <Trans i18nKey="account:emailLabel" />
        </label>
        <Input id="account-email-readonly" data-test="account-email-readonly" readOnly value={email} />
        <p className="text-muted-foreground text-xs">
          <Trans i18nKey="account:managedByIdentityProvider" />
        </p>
      </div>
    </div>
  );
}

export function IdentityPasswordViaIdP() {
  return (
    <div className="flex flex-col space-y-3">
      <p className="text-muted-foreground text-sm">
        <Trans i18nKey="account:passwordManagedByIdentityProvider" />
      </p>
      <IdPManageLink fragment="security/signingin" />
    </div>
  );
}

export function IdentityMfaViaIdP() {
  return (
    <div className="flex flex-col space-y-3">
      <p className="text-muted-foreground text-sm">
        <Trans i18nKey="account:mfaManagedByIdentityProvider" />
      </p>
      <IdPManageLink fragment="security/signingin" />
    </div>
  );
}

export function IdentityLinkedAccountsViaIdP() {
  return (
    <div className="flex flex-col space-y-3">
      <p className="text-muted-foreground text-sm">
        <Trans i18nKey="account:linkedAccountsManagedByIdentityProvider" />
      </p>
      <IdPManageLink fragment="security/linked-accounts" />
    </div>
  );
}