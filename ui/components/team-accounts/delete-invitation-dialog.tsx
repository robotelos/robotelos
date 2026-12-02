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
  revokeInvitation,
} from '~/lib/accounts/accounts-client';

type DeleteInvitationDialogProps = {
  isOpen: boolean;
  setIsOpen: (isOpen: boolean) => void;
  accountId: string;
  invitationId: string;
  onDone: () => void;
};

// Confirms and then revokes a pending invitation (RevokeAccountInvitation of the Control API).
export function DeleteInvitationDialog(props: DeleteInvitationDialogProps) {
  const { isOpen, setIsOpen, ...target } = props;

  return (
    <AlertDialog open={isOpen} onOpenChange={setIsOpen}>
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>
            <Trans i18nKey="teams:deleteInvitation" />
          </AlertDialogTitle>
          <AlertDialogDescription>
            <Trans i18nKey="teams:deleteInvitationDialogDescription" />
          </AlertDialogDescription>
        </AlertDialogHeader>

        <RevokeForm {...target} close={() => setIsOpen(false)} />
      </AlertDialogContent>
    </AlertDialog>
  );
}

function RevokeForm({
  accountId,
  invitationId,
  onDone,
  close,
}: Pick<DeleteInvitationDialogProps, 'accountId' | 'invitationId' | 'onDone'> & { close: () => void }) {
  const [busy, startTransition] = useTransition();
  const [failed, setFailed] = useState(false);

  const revoke = () =>
    startTransition(async () => {
      try {
        await revokeInvitation(accountId, invitationId);
      } catch {
        setFailed(true);
        return;
      }
      close();
      onDone();
    });

  return (
    <form
      data-test="delete-invitation-form"
      onSubmit={(event) => {
        event.preventDefault();
        revoke();
      }}
    >
      <div className="flex flex-col gap-y-6">
        <p className="text-muted-foreground text-sm">
          <Trans i18nKey="common:modalConfirmationQuestion" />
        </p>

        {failed && (
          <Alert variant="destructive">
            <AlertTitle>
              <Trans i18nKey="teams:deleteInvitationErrorTitle" />
            </AlertTitle>
            <AlertDescription>
              <Trans i18nKey="teams:deleteInvitationErrorMessage" />
            </AlertDescription>
          </Alert>
        )}

        <AlertDialogFooter>
          <AlertDialogCancel>
            <Trans i18nKey="common:cancel" />
          </AlertDialogCancel>
          <Button type="submit" variant="destructive" disabled={busy}>
            <Trans i18nKey="teams:deleteInvitation" />
          </Button>
        </AlertDialogFooter>
      </div>
    </form>
  );
}
