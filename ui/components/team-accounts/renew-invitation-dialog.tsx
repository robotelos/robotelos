'use client';

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import {
  useState,
  useTransition,
} from 'react';

import {
  Trans,
} from '~/components/app/trans';
import {
  Alert,
  AlertDescription,
  AlertTitle,
} from '~/components/ui/alert';
import {
  AlertDialog,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '~/components/ui/alert-dialog';
import {
  Button,
} from '~/components/ui/button';
import {
  createInvitation,
} from '~/lib/accounts/accounts-client';
import {
  invitationLink,
} from '~/lib/accounts/accounts-wire';

import {
  InvitationLink,
} from './invitation-link';

type RenewInvitationDialogProps = {
  isOpen: boolean;
  setIsOpen: (isOpen: boolean) => void;
  accountId: string;
  email: string;
  role: string;
  onDone: () => void;
};

// The Control API renews an invitation when the same address and role are invited again
// (CreateAccountInvitation refreshes the pending one). The answer carries a new link, which is
// shown here because nothing is sent by mail.
export function RenewInvitationDialog(props: RenewInvitationDialogProps) {
  const { isOpen, setIsOpen, accountId, email, role, onDone } = props;
  const [busy, startTransition] = useTransition();
  const [failed, setFailed] = useState(false);
  const [link, setLink] = useState<string | undefined>();

  const renew = () =>
    startTransition(async () => {
      try {
        const { token } = await createInvitation(accountId, email, role);
        setFailed(false);
        if (token) {
          setLink(invitationLink(window.location.origin, token));
          return;
        }
        setLink(undefined);
        setIsOpen(false);
        onDone();
      } catch {
        setFailed(true);
      }
    });

  // Once the link has been seen, closing re-reads the list: the row of an expired invitation turns
  // into an active one and the dialog that belonged to the row goes with it.
  const handleOpenChange = (next: boolean) => {
    setIsOpen(next);
    if (!next && link) onDone();
  };

  return (
    <AlertDialog open={isOpen} onOpenChange={handleOpenChange}>
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>
            <Trans i18nKey="teams:renewInvitation" />
          </AlertDialogTitle>
          <AlertDialogDescription>
            <Trans i18nKey="teams:renewInvitationDialogDescription" values={{ email }} />
          </AlertDialogDescription>
        </AlertDialogHeader>

        <form
          onSubmit={(event) => {
            event.preventDefault();
            renew();
          }}
        >
          <div className="flex flex-col gap-y-6">
            {link ? (
              <div className="flex flex-col gap-y-2">
                <p className="text-muted-foreground text-sm">
                  <Trans i18nKey="teams:invitationLinkHint" />
                </p>
                <InvitationLink email={email} link={link} />
              </div>
            ) : (
              <p className="text-muted-foreground text-sm">
                <Trans i18nKey="common:modalConfirmationQuestion" />
              </p>
            )}

            {failed && (
              <Alert variant="destructive">
                <AlertTitle>
                  <Trans i18nKey="teams:renewInvitationErrorTitle" />
                </AlertTitle>
                <AlertDescription>
                  <Trans i18nKey="teams:renewInvitationErrorDescription" />
                </AlertDescription>
              </Alert>
            )}

            <AlertDialogFooter>
              <AlertDialogCancel>
                <Trans
                  i18nKey={link ? 'common:close' : 'common:cancel'}
                  defaults={link ? 'Close' : 'Cancel'}
                />
              </AlertDialogCancel>

              {!link && (
                <Button disabled={busy} data-test="confirm-renew-invitation">
                  <Trans i18nKey="teams:renewInvitation" />
                </Button>
              )}
            </AlertDialogFooter>
          </div>
        </form>
      </AlertDialogContent>
    </AlertDialog>
  );
}
