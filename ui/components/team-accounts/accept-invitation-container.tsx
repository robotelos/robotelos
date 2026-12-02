'use client';

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import {
  useState,
  useTransition,
} from 'react';

import {
  Heading,
} from '~/components/app/heading';
import {
  Trans,
} from '~/components/app/trans';
import {
  Alert,
  AlertDescription,
} from '~/components/ui/alert';
import {
  Button,
} from '~/components/ui/button';
import {
  Separator,
} from '~/components/ui/separator';
import {
  acceptInvitation,
} from '~/lib/accounts/accounts-client';

import {
  SignOutInvitationButton,
} from './sign-out-invitation-button';

type AcceptInvitationContainerProps = {
  inviteToken: string;
  email: string;
  accountName: string;
  signOutNext: string;
  onAccepted: (account: { id: string }) => void;
};

// Shown to an invited person: a heading and text naming the project, a "continue as <email>" button
// that calls AcceptInvitation of the Control API, and below a separator the way to sign in as someone
// else. Accounts have no picture here, so none is shown.
export function AcceptInvitationContainer({
  inviteToken,
  email,
  accountName,
  signOutNext,
  onAccepted,
}: AcceptInvitationContainerProps) {
  const [pending, startTransition] = useTransition();
  const [problem, setProblem] = useState<string | null>(null);

  const accept = () => {
    setProblem(null);
    startTransition(async () => {
      try {
        onAccepted(await acceptInvitation(inviteToken));
      } catch (cause) {
        setProblem(cause instanceof Error && cause.message ? cause.message : 'teams:joinFailed');
      }
    });
  };

  return (
    <div className="flex flex-col items-center space-y-4">
      <Heading level={4} className="text-center">
        <Trans i18nKey="teams:acceptInvitationHeading" values={{ accountName }} />
      </Heading>

      <div className="text-center text-sm text-muted-foreground">
        <Trans i18nKey="teams:acceptInvitationDescription" values={{ accountName }} />
      </div>

      <div className="flex w-full flex-col space-y-4">
        <form
          data-test="join-team-form"
          className="w-full"
          onSubmit={(event) => {
            event.preventDefault();
            accept();
          }}
        >
          <Button type="submit" disabled={pending} className="w-full">
            <Trans
              i18nKey={pending ? 'teams:joiningTeam' : 'teams:continueAs'}
              values={{ accountName, email }}
            />
          </Button>
        </form>

        {problem && (
          <Alert variant="destructive" data-test="join-error">
            <AlertDescription>
              <Trans i18nKey={problem} defaults={problem} />
            </AlertDescription>
          </Alert>
        )}

        <Separator />

        <SignOutInvitationButton nextPath={signOutNext} />

        <span className="text-center text-xs text-muted-foreground">
          <Trans i18nKey="teams:signInWithDifferentAccountDescription" />
        </span>
      </div>
    </div>
  );
}
