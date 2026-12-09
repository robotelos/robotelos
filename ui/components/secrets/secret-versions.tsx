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
import { readSecretVersions, revokeVersion, type VersionRow } from '~/lib/secrets/secret-versions';

import { SecretVersionTable } from './secret-version-table';

/** One secret to show: the id segment of its reference, and a label when the card shows several (an MCP binding's environment). */
export interface SecretSource {
  id: string;
  label?: string;
}

/**
 * The fleet versions of the credentials of a resource, their state per environment and a Revoke button with a
 * confirmation step. A secret with no granted version, or one this member may not read, shows an empty state.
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
    onSettled: () => {
      setPending(null);
      void queryClient.invalidateQueries({ queryKey });
    },
  });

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
      ) : (
        <SecretVersionTable versions={versions.data.versions} onRevoke={setPending} />
      )}
      {revoke.isError ? (
        <Alert variant="destructive" className="mt-2" data-test="secret-revoke-error" role="alert">
          <AlertDescription>The revocation was refused: {revoke.error.message || 'the server did not accept it'}.</AlertDescription>
        </Alert>
      ) : null}

      <AlertDialog open={pending !== null} onOpenChange={(open) => { if (!open && !revoke.isPending) setPending(null); }}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Revoke this version?</AlertDialogTitle>
            <AlertDialogDescription>
              Version {pending?.versionId} in {pending?.environment}: every fleet that holds it stops using it with its next
              snapshot. This cannot be undone.
            </AlertDialogDescription>
          </AlertDialogHeader>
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
