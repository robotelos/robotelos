'use client';

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import type {
  ReactNode,
} from 'react';

import {
  useTranslation,
} from 'react-i18next';

import {
  LanguageSelector,
} from '~/components/app/language-selector';
import {
  Loading,
} from '~/components/app/loading';
import {
  Trans,
} from '~/components/app/trans';
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '~/components/ui/card';

import {
  usePersonalAccountData,
} from '../hooks/use-personal-account-data';

import {
  AccountDangerZone,
} from './account-danger-zone';
import {
  IdentityEmailReadOnly,
  IdentityLinkedAccountsViaIdP,
  IdentityMfaViaIdP,
  IdentityPasswordViaIdP,
} from './identity-idp-settings';
import {
  UpdateAccountDetailsFormContainer,
} from './update-account-details-form-container';
import {
  UpdateAccountImageContainer,
} from './update-account-image-container';

export type PersonalAccountSettingsFeatures = {
  enablePasswordUpdate: boolean;
  showLinkEmailOption: boolean;
  /** True: separate cards for email, password, MFA and linked accounts; false: only the email card. */
  enableIdentitySettings: boolean;
  enableAccountLinking: boolean;
  enableAccountDeletion: boolean;
};

// One settings section: a card with a heading, a short text (both translation keys) and the content.
function Section({
  title,
  description,
  className,
  children,
}: {
  title: string;
  description: string;
  className?: string;
  children: ReactNode;
}) {
  return (
    <Card className={className}>
      <CardHeader>
        <CardTitle>
          <Trans i18nKey={title} />
        </CardTitle>
        <CardDescription>
          <Trans i18nKey={description} />
        </CardDescription>
      </CardHeader>
      <CardContent>{children}</CardContent>
    </Card>
  );
}

// More than one real language is configured (the pseudo language 'cimode' does not count).
function useHasLanguageChoice() {
  const { i18n } = useTranslation();
  const configured = (i18n?.options?.supportedLngs as string[]) ?? [];
  return configured.filter((lng) => lng !== 'cimode').length > 1;
}

export function PersonalAccountSettingsContainer({
  userId,
  features,
}: {
  userId: string;
  features: PersonalAccountSettingsFeatures;
  paths: {
    callback: string;
  };
  providers: readonly string[];
}) {
  const hasLanguageChoice = useHasLanguageChoice();
  const account = usePersonalAccountData(userId);

  if (account.isPending) {
    return <Loading className="min-h-[40vh]" />;
  }

  if (account.isError || !account.data) {
    return (
      <p data-test="account-error" className="text-sm text-destructive">
        <Trans i18nKey={'account:loadError'} />
      </p>
    );
  }

  const emailSection = (
    <Section title="account:updateEmailCardTitle" description="account:updateEmailCardDescription">
      <IdentityEmailReadOnly />
    </Section>
  );

  return (
    <div className="flex w-full flex-col space-y-4 pb-32">
      <Section title="account:accountImage" description="account:accountImageDescription">
        <UpdateAccountImageContainer user={account.data} ownerUserId={userId} />
      </Section>

      <Section title="account:name" description="account:nameDescription">
        <UpdateAccountDetailsFormContainer user={account.data} ownerUserId={userId} />
      </Section>

      {hasLanguageChoice && (
        <Section title="account:language" description="account:languageDescription">
          <LanguageSelector />
        </Section>
      )}

      {emailSection}

      {features.enableIdentitySettings && (
        <>
          <Section title="account:updatePasswordCardTitle" description="account:updatePasswordCardDescription">
            <IdentityPasswordViaIdP />
          </Section>

          <Section title="account:multiFactorAuth" description="account:multiFactorAuthDescription">
            <IdentityMfaViaIdP />
          </Section>

          <Section title="account:linkedAccounts" description="account:linkedAccountsDescription">
            <IdentityLinkedAccountsViaIdP />
          </Section>
        </>
      )}

      {features.enableAccountDeletion && (
        <Section
          title="account:dangerZone"
          description="account:dangerZoneDescription"
          className={'border-destructive'}
        >
          <AccountDangerZone />
        </Section>
      )}
    </div>
  );
}
