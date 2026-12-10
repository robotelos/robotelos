// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { Badge } from '~/components/ui/badge';
import { Button } from '~/components/ui/button';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '~/components/ui/table';
import type { VersionRow, VersionStateName } from '~/lib/secrets/secret-versions';

const meaning: Record<VersionStateName, string> = {
  GRANTED: 'In use; not revoked.',
  PENDING: 'Revoked; not every fleet that holds it has confirmed yet.',
  REVOKED: 'Revoked and confirmed by every fleet that holds it.',
  UNRESOLVED: 'Revoked; a fleet reported that it could not apply the revocation.',
  UNSPECIFIED: 'The state is not known.',
};

/**
 * The versions of one secret per environment, and a Revoke button for each granted one. It shows no value: there is none.
 * The button is offered to every member, as every other control of the workspace: the UI knows no permissions, the server
 * refuses a member without the manage permission and the dialog says so.
 */
export function SecretVersionTable({ versions, onRevoke }: { versions: readonly VersionRow[]; onRevoke: (row: VersionRow) => void }) {
  return (
    <Table>
      <TableHeader>
        <TableRow>
          <TableHead>Environment</TableHead>
          <TableHead>Version</TableHead>
          <TableHead>State</TableHead>
          <TableHead className="sr-only">Action</TableHead>
        </TableRow>
      </TableHeader>
      <TableBody>
        {versions.map((row) => (
          <TableRow
            key={`${row.environment}/${row.versionId}`}
            data-test="secret-version"
            data-environment={row.environment}
            data-state={row.state}
          >
            <TableCell>{row.environment}</TableCell>
            <TableCell className="font-mono text-xs">{row.versionId}</TableCell>
            <TableCell>
              <Badge variant="outline" data-test="secret-version-state">{row.state}</Badge>
              <span className="text-muted-foreground ml-2 text-xs">{meaning[row.state]}</span>
            </TableCell>
            <TableCell className="text-right">
              {row.state === 'GRANTED' ? (
                <Button
                  type="button"
                  variant="destructive"
                  size="sm"
                  data-test="secret-version-revoke"
                  aria-label={`Revoke version ${row.versionId} in ${row.environment}`}
                  onClick={() => onRevoke(row)}
                >
                  Revoke
                </Button>
              ) : null}
            </TableCell>
          </TableRow>
        ))}
      </TableBody>
    </Table>
  );
}
