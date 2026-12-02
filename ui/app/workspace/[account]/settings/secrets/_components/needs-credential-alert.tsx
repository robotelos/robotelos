'use client';

import { KeyRound } from 'lucide-react';
import { useTranslation } from 'react-i18next';

import { Alert, AlertDescription, AlertTitle } from '~/components/ui/alert';

/**
 * The notice on a model's or an MCP server's page that it has no key to run
 * with (#1640) -- most often because its key was revoked on the Secrets page.
 * What used the key says so here, instead of failing with a provider's error.
 */
export function NeedsCredentialAlert(props: {
  kind: 'model' | 'mcp-server';
  /** For an MCP server: the connections that lost their key. */
  connections?: readonly string[];
}) {
  const { t } = useTranslation('teams');
  const connections = props.connections ?? [];

  return (
    <Alert variant="destructive" data-test="needs-credential">
      <KeyRound className="size-4" />
      <AlertTitle>{t('secrets.needsCredential.title')}</AlertTitle>
      <AlertDescription>
        {props.kind === 'model'
          ? t('secrets.needsCredential.model')
          : t('secrets.needsCredential.mcpServer', {
              count: connections.length,
              connections: connections.join(', '),
            })}
      </AlertDescription>
    </Alert>
  );
}
