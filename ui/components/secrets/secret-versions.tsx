'use client';

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { useState } from 'react';

import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { Alert, AlertDescription } from '~/components/ui/alert';
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '~/components/ui/alert-dialog';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '~/components/ui/card';
import { readSecretVersions, revokeErrorText, revokeVersion, type VersionRow } from '~/lib/secrets/secret-versions';

import { SecretVersionTable } from './secret-version-table';

/** One secret to show: the id segment of its reference, and a label when the card shows several (an MCP binding's environment). */
export interface SecretSource {
  id: string;
  label?: string;
}

/**
 * The fleet versions of the credentials of a resource, their state per environment and a Revoke button with a
 * confirmation step. A secret with no granted version shows an empty state; one this member may not read says so, without
 * saying whether it exists. The button is shown to every member: the server decides, and a refusal is shown in the dialog.
 */
export function SecretVersions({ accountId, secrets }: { accountId: string; secrets: readonly SecretSource[] }) {
  return (
    <Card className="mt-6" data-test="secret-versions">
      <CardHeader>
        <CardTitle>Credential versions</CardTitle>
        <CardDescription>
          The versions of the credential that fleets hold, per environment. Revoke a version that leaked: fleets stop using it.
        </CardDescription>
      </CardHeader>
      <CardContent className="space-y-4">
        {secrets.map((source) => (
          <SecretVersionList key={source.id} accountId={accountId} source={source} />
        ))}
      </CardContent>
    </Card>
  );
}

function SecretVersionList({ accountId, source }: { accountId: string; source: SecretSource }) {
  const queryClient = useQueryClient();
  const queryKey = ['secret-versions', accountId, source.id];
  const versions = useQuery({ queryKey, queryFn: () => readSecretVersions(accountId, source.id), refetchOnWindowFocus: false, retry: false });
  const [pending, setPending] = useState<VersionRow | null>(null);
  const revoke = useMutation({
    mutationFn: (row: VersionRow) => revokeVersion(accountId, source.id, row.versionId),
    // A refusal keeps the dialog open with its reason; only a success closes it.
    onSuccess: () => setPending(null),
    onSettled: () => {
      void queryClient.invalidateQueries({ queryKey });
    },
  });
  // One mutation serves every row: its error belongs to the dialog that showed it and is dropped when one opens or closes.
  const openDialog = (row: VersionRow) => {
    revoke.reset();
    setPending(row);
  };
  const closeDialog = () => {
    if (revoke.isPending) return;
    revoke.reset();
    setPending(null);
  };

  return (
    <section data-test="secret-version-list" data-secret={source.id} aria-label={source.label ?? 'Credential'}>
      {source.label ? <h4 className="mb-2 text-sm font-semibold">{source.label}</h4> : null}
      {versions.isPending ? (
        <p className="text-muted-foreground text-sm">Loading…</p>
      ) : versions.isError ? (
        <Alert variant="destructive">
          <AlertDescription>The credential versions could not be loaded.</AlertDescription>
        </Alert>
      ) : versions.data.kind === 'empty' ? (
        <p className="text-muted-foreground text-sm" data-test="secret-versions-empty">
          No credential version has been granted to a fleet yet.
        </p>
      ) : versions.data.kind === 'forbidden' ? (
        <p className="text-muted-foreground text-sm" data-test="secret-versions-forbidden">
          You may not read the credential versions.
        </p>
      ) : (
        <SecretVersionTable versions={versions.data.versions} onRevoke={openDialog} />
      )}

      <AlertDialog open={pending !== null} onOpenChange={(open) => { if (!open) closeDialog(); }}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Revoke this version?</AlertDialogTitle>
            <AlertDialogDescription>
              {pending
                ? `Version ${pending.versionId} in ${pending.environment}: every fleet that holds it stops using it with its next snapshot. This cannot be undone.`
                : null}
            </AlertDialogDescription>
          </AlertDialogHeader>
          {revoke.isError ? (
            <Alert variant="destructive" data-test="secret-revoke-error" role="alert">
              <AlertDescription>{revokeErrorText(revoke.error)}</AlertDescription>
            </Alert>
          ) : null}
          <AlertDialogFooter>
            {/* The safe answer holds the focus, so that Enter never confirms by accident. */}
            <AlertDialogCancel disabled={revoke.isPending} autoFocus>Cancel</AlertDialogCancel>
            <AlertDialogAction
              disabled={revoke.isPending}
              data-test="secret-version-revoke-confirm"
              className="bg-destructive hover:bg-destructive/90 text-white"
              onClick={(e) => { e.preventDefault(); if (pending) revoke.mutate(pending); }}
            >
              {revoke.isPending ? 'Revoking…' : 'Revoke'}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </section>
  );
}
