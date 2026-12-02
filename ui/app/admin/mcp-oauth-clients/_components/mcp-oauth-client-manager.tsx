'use client';

import { useTransition } from 'react';

import { isHTTPAccessFallbackError } from 'next/dist/client/components/http-access-fallback/http-access-fallback';
import { isRedirectError } from 'next/dist/client/components/redirect-error';

import { Ban, RotateCcw, ShieldCheck, Trash2 } from 'lucide-react';

import { Badge } from '~/components/ui/badge';
import { Button } from '~/components/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '~/components/ui/card';
import { toast } from 'sonner';

import { OAuthClientTable } from '~/components/oauth-clients/oauth-client-table';

import { MAX_CLIENT_STATUS_BATCH } from '../_lib/status-batch-limit';
import type { McpOAuthClientRow } from '../_lib/mcp-oauth-client-wire';
import { deleteMcpOAuthClientsAction, setMcpOAuthClientsStatusAction } from '../actions';
import { McpOAuthClientsFilters } from './mcp-oauth-clients-filters';

type Status = McpOAuthClientRow['status'];

const STATUS_LABELS: Record<Status, string> = {
  pending: 'pending review',
  trusted: 'trusted',
  blocked: 'blocked',
};

function reportActionError(error: unknown) {
  // Next signals navigation and notFound()/forbidden() by throwing. Re-throw so the framework handles it, otherwise the
  // raw internal digest ends up in a toast.
  if (isRedirectError(error) || isHTTPAccessFallbackError(error)) {
    throw error;
  }

  toast.error(error instanceof Error ? error.message : 'Failed to update client status.');
}

// The actions answer a refusal as data (Next.js redacts a thrown error); the table reports a thrown one.
async function setStatusOf(ids: string[], status: Status) {
  const result = await setMcpOAuthClientsStatusAction({ clientIds: ids, status });
  if (!result.success) throw new Error(result.error);
  return result.updated;
}

async function deleteClients(ids: string[]) {
  const result = await deleteMcpOAuthClientsAction({ clientIds: ids });
  if (!result.success) throw new Error(result.error);
  return result.deleted;
}

function StatusBadge({ status }: { status: Status }) {
  if (status === 'trusted') {
    return <Badge variant="success">Trusted</Badge>;
  }
  if (status === 'blocked') {
    return <Badge variant="destructive">Blocked</Badge>;
  }
  return <Badge variant="warning">Pending review</Badge>;
}

function RowStatusActions({ row, disabled }: { row: McpOAuthClientRow; disabled: boolean }) {
  const [pending, startTransition] = useTransition();
  const busy = pending || disabled;

  const setStatus = (status: Status) => {
    startTransition(async () => {
      try {
        await setStatusOf([row.id], status);
        toast.success(`${row.client_name ?? row.client_id} → ${STATUS_LABELS[status]}.`);
      } catch (error) {
        reportActionError(error);
      }
    });
  };

  return (
    <>
      {row.status !== 'trusted' && (
        <Button size="sm" variant="outline" disabled={busy} onClick={() => setStatus('trusted')}>
          Trust
        </Button>
      )}
      {row.status !== 'blocked' && (
        <Button size="sm" variant="outline" disabled={busy} onClick={() => setStatus('blocked')}>
          Block
        </Button>
      )}
      {row.status !== 'pending' && (
        <Button size="sm" variant="ghost" disabled={busy} onClick={() => setStatus('pending')}>
          Reset
        </Button>
      )}
    </>
  );
}

function AccessCell({ row }: { row: McpOAuthClientRow }) {
  // What a client may do follows from its status: the scopes of its tokens. Shown in the list because it is what the
  // decision to trust changes.
  const text =
    row.status === 'trusted' ? 'Read and write' : row.status === 'blocked' ? 'None (disabled)' : 'Read only';
  const detail =
    row.status === 'trusted'
      ? 'Its tokens carry mcp:read and mcp:write.'
      : row.status === 'blocked'
        ? 'The client is disabled: it gets no new tokens.'
        : 'Its tokens carry mcp:read only, so it cannot change anything. Trusting it adds mcp:write.';
  return (
    <span className="text-muted-foreground text-xs" title={detail}>
      {text}
    </span>
  );
}

function statusSummary(count: number, updated: number, status: Status): string {
  // Report the shortfall only when there is one: a client can be deleted between listing it and acting on it.
  return updated === count
    ? `${count} ${count === 1 ? 'client' : 'clients'} → ${STATUS_LABELS[status]}.`
    : `${updated} of ${count} clients → ${STATUS_LABELS[status]}. The rest no longer exist.`;
}

export function McpOAuthClientManager({ rows, isFiltered }: { rows: readonly McpOAuthClientRow[]; isFiltered: boolean }) {
  async function setStatus(selection: readonly McpOAuthClientRow[], status: Status) {
    const ids = selection.map((row) => row.id);
    return statusSummary(ids.length, await setStatusOf(ids, status), status);
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle className="text-base">Self-registered clients</CardTitle>
        <CardDescription>
          MCP clients self-register (RFC 7591) with the authorization server before a person ever sees the consent screen — that endpoint is
          intentionally open, so this list is the actual trust boundary. A new client starts <code>pending</code> and its tokens carry only the
          scope <code>mcp:read</code>, so it can read but not change anything, whatever it asks for. Mark a reviewed client <code>trusted</code> to
          add <code>mcp:write</code>, or <code>blocked</code> to disable it.
        </CardDescription>
        <CardDescription>
          <span className="font-medium">Promoting a client does not change tokens it already holds.</span> The scope is fixed when a token is
          issued, so a client that connected while <code>pending</code> keeps read-only access until its person signs in again. Delete or
          block a client to cut off its sessions.
        </CardDescription>
      </CardHeader>
      <CardContent className="space-y-4">
        <McpOAuthClientsFilters />

        <OAuthClientTable
          rows={rows}
          getId={(row) => row.id}
          getLabel={(row) => row.client_name ?? row.client_id}
          dataTest="mcp-oauth-clients-table"
          selectAllDataTest="select-all-oauth-clients"
          maxBatch={MAX_CLIENT_STATUS_BATCH}
          emptyMessage={isFiltered ? 'No clients match the current filters.' : 'No clients have self-registered yet.'}
          onError={reportActionError}
          columns={[
            {
              header: 'Name',
              /*
                CAPPED, and this is load-bearing rather than cosmetic. `client_name` is whatever a self-registering client sends,
                and that endpoint is open by design. One client registered with a 255-character name stretched this column and
                pushed the Trust/Block buttons off the right edge. `truncate` alone does nothing: it needs the max-width to bite.
                The full value stays available on hover.
              */
              className: 'max-w-[16rem] font-medium',
              cell: (row) =>
                row.client_name ? (
                  <div className="truncate" title={row.client_name}>
                    {row.client_name}
                  </div>
                ) : (
                  <span className="text-muted-foreground">—</span>
                ),
            },
            {
              header: 'Client ID',
              cell: (row) => <code className="text-xs">{row.client_id}</code>,
            },
            {
              header: 'Redirect URIs',
              // Same exposure as the name above.
              className: 'max-w-[18rem]',
              cell: (row) => (
                <ul className="text-muted-foreground text-xs">
                  {row.redirect_uris.map((uri) => (
                    <li key={uri} className="truncate" title={uri}>
                      {uri}
                    </li>
                  ))}
                </ul>
              ),
            },
            { header: 'Access', cell: (row) => <AccessCell row={row} /> },
            { header: 'Sessions', className: 'text-muted-foreground text-xs', cell: (row) => row.sessions },
            {
              header: 'Status',
              cell: (row) => <StatusBadge status={row.status} />,
            },
          ]}
          rowActions={(row, { busy }) => <RowStatusActions row={row} disabled={busy} />}
          deleteActionId="delete"
          bulkActions={[
            {
              id: 'trust',
              label: 'Trust selected',
              icon: <ShieldCheck className="h-3.5 w-3.5" />,
              dataTest: 'bulk-trust-oauth-clients-button',
              confirm: {
                title: (count) => `Trust ${count} ${count === 1 ? 'client' : 'clients'}?`,
                description: () =>
                  'Trusting adds the scope mcp:write, so these clients can change things on behalf of the person who signs in. Only do this for clients you have actually reviewed.',
                confirmLabel: 'Trust',
                dataTest: 'confirm-bulk-trust-oauth-clients',
              },
              run: (selection) => setStatus(selection, 'trusted'),
            },
            {
              id: 'block',
              label: 'Block selected',
              icon: <Ban className="h-3.5 w-3.5" />,
              dataTest: 'bulk-block-oauth-clients-button',
              run: (selection) => setStatus(selection, 'blocked'),
            },
            {
              id: 'reset',
              label: 'Reset selected',
              icon: <RotateCcw className="h-3.5 w-3.5" />,
              variant: 'ghost',
              dataTest: 'bulk-reset-oauth-clients-button',
              run: (selection) => setStatus(selection, 'pending'),
            },
            {
              id: 'delete',
              label: 'Delete selected',
              icon: <Trash2 className="h-3.5 w-3.5" />,
              variant: 'ghost',
              destructive: true,
              dataTest: 'bulk-delete-oauth-clients-button',
              confirm: {
                title: (count) => `Delete ${count} ${count === 1 ? 'client' : 'clients'}?`,
                description: (selection) => <DeleteDescription trusted={selection.filter((row) => row.status === 'trusted').length} />,
                confirmLabel: 'Delete',
                dataTest: 'confirm-bulk-delete-oauth-clients',
              },
              run: async (selection) => {
                const deleted = await deleteClients(selection.map((row) => row.id));
                return `Deleted ${deleted} ${deleted === 1 ? 'registration' : 'registrations'}.`;
              },
            },
          ]}
        />
      </CardContent>
    </Card>
  );
}

/** Deleting a trusted client ends its sessions, so the confirm says so. */
function DeleteDescription({ trusted }: { trusted: number }) {
  return (
    <>
      This cannot be undone. Deleting a registration also ends the sessions the client holds
      {trusted > 0 ? (
        <>
          {' '}
          — and {trusted} of these {trusted === 1 ? 'is' : 'are'} <code>trusted</code>, so anyone currently using {trusted === 1 ? 'it' : 'them'} loses
          access
        </>
      ) : null}
      . Registration is open by design, so this is not a ban: the same software can self-register again under a new client ID. Use{' '}
      <code>blocked</code> to neutralise a client, and delete once it is inert.
    </>
  );
}