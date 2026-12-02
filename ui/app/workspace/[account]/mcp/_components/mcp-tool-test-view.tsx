'use client';

import { useMemo, useState, useTransition } from 'react';

import { useTranslation } from 'react-i18next';

import { isActionRefusal } from '~/lib/action-refusal';
import { Alert, AlertDescription, AlertTitle } from '~/components/ui/alert';
import { Badge } from '~/components/ui/badge';
import { Button } from '~/components/ui/button';
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '~/components/ui/card';
import { Checkbox } from '~/components/ui/checkbox';
import { Label } from '~/components/ui/label';
import { Textarea } from '~/components/ui/textarea';

import {
  type JsonSchemaNode,
  isTrivialJsonSchema,
  normalizeJsonSchema,
  stringifyJsonSchema,
} from '../_lib/json-schema';
import type { McpCallOutcome } from '../_lib/mcp-wire';
import { callMcpToolAction } from '../_lib/server/mcp-tool-actions';
import { JsonSchemaForm } from './json-schema-form';

interface McpToolTestViewProps {
  /** The account of the page URL; the call is made in it. */
  account: string;
  tool: {
    id: string;
    name: string;
    title?: string | null;
    description?: string | null;
    input_schema: JsonSchemaNode | null;
    output_schema?: Record<string, unknown> | null;
    /** The platform decides: a tool needs approval unless it reports readOnlyHint. */
    needs_approval?: boolean;
  };
  server: {
    id: string;
    name: string;
    url: string;
    auth_type: string;
    transport_type?: string | null;
    forward_user_token?: boolean | null;
  };
}

interface ExecutionResult {
  outcome: McpCallOutcome;
  duration: number;
}

export function McpToolTestView({
  account,
  tool,
  server,
}: McpToolTestViewProps) {
  const { t } = useTranslation('mcp');
  const [isPending, startTransition] = useTransition();
  const [inputMode, setInputMode] = useState<'form' | 'json'>('form');
  const [rawInput, setRawInput] = useState<string>(() =>
    JSON.stringify({}, null, 2),
  );
  const [result, setResult] = useState<ExecutionResult | null>(null);
  const [error, setError] = useState<string | null>(null);
  // A tool that may change data runs only after an explicit confirmation (confirm: true).
  const needsApproval = tool.needs_approval ?? true;
  const [confirmed, setConfirmed] = useState(false);

  const inputSchemaIsTrivial = useMemo(
    () => isTrivialJsonSchema(tool.input_schema),
    [tool.input_schema],
  );

  const outputSchemaIsTrivial = useMemo(
    () => !tool.output_schema || isTrivialJsonSchema(tool.output_schema),
    [tool.output_schema],
  );

  const normalizedInputSchema = normalizeJsonSchema(tool.input_schema);
  const normalizedOutputSchema = tool.output_schema
    ? normalizeJsonSchema(tool.output_schema)
    : undefined;
  const inputSchemaString = stringifyJsonSchema(normalizedInputSchema);
  const outputSchemaString = normalizedOutputSchema
    ? stringifyJsonSchema(normalizedOutputSchema)
    : stringifyJsonSchema(null);

  const inputProperties = Object.entries(
    normalizedInputSchema.properties ?? {},
  );
  const hasInputFields = inputProperties.length > 0;

  const inputSchemaDescription = hasInputFields
    ? t('schemaFields', {
        defaultValue: 'Field definitions and raw schema',
      })
    : inputSchemaIsTrivial
      ? t('schemaNotAdvertisedInput')
      : t('noInputRequired', {
          defaultValue: 'This tool does not require any input parameters.',
        });

  async function handleExecute(formValues?: Record<string, unknown>) {
    setError(null);
    setResult(null);

    startTransition(async () => {
      try {
        const payload = formValues ?? parseRawInput(rawInput);

        const response = await callMcpToolAction(
          account,
          tool.id,
          payload,
          confirmed,
        );

        // A refusal comes back as data (a thrown message is masked in
        // production builds): the tool was not run.
        if (isActionRefusal(response)) {
          setError(response.message);
          return;
        }

        setResult({
          outcome: response.outcome,
          duration: response.durationMs,
        });
        if (response.outcome.kind === 'failed') {
          setError(response.outcome.error);
        }
      } catch (err) {
        console.error(err);
        const message = err instanceof Error ? err.message : 'Unknown error';
        setError(message);
      }
    });
  }

  function parseRawInput(value: string) {
    try {
      return value.trim() ? JSON.parse(value) : {};
    } catch {
      throw new Error(
        t('invalidJson', {
          defaultValue: 'Invalid JSON. Please correct the input.',
        }),
      );
    }
  }

  return (
    <div className="space-y-6">
      <Card>
        <CardHeader>
          <CardTitle>{tool.title || tool.name}</CardTitle>
        </CardHeader>
        <CardContent className="space-y-3 text-sm">
          <div className="flex flex-wrap gap-3">
            <Badge variant={needsApproval ? 'destructive' : 'secondary'}>
              {needsApproval
                ? t('approvalRequired', { defaultValue: 'Requires approval' })
                : t('approvalNotRequired', { defaultValue: 'Auto-approved' })}
            </Badge>
            <Badge variant="outline">{server.name}</Badge>
            {server.forward_user_token ? (
              <Badge variant="destructive">{t('authTokenInfo')}</Badge>
            ) : null}
          </div>
          <div>
            <span className="mr-2 font-medium">{t('server')}</span>
            <span className="text-muted-foreground text-sm">{server.url}</span>
          </div>
        </CardContent>
      </Card>

      <div className="flex flex-col gap-6">
        {needsApproval ? (
          <Alert data-test="mcp-tool-confirm-panel">
            <AlertTitle>
              {t('confirmRunTitle', {
                defaultValue: 'This tool may change data',
              })}
            </AlertTitle>
            <AlertDescription className="space-y-3">
              <p>
                {t('confirmRunDescription', {
                  defaultValue:
                    'The server does not say that this tool only reads. Running it here is a real call and may have an effect. Confirm to run it.',
                })}
              </p>
              <div className="flex items-center gap-2">
                <Checkbox
                  id="mcp-tool-confirm"
                  data-test="mcp-tool-confirm"
                  checked={confirmed}
                  onCheckedChange={(checked) => setConfirmed(checked === true)}
                />
                <Label htmlFor="mcp-tool-confirm">
                  {t('confirmRunLabel', {
                    defaultValue: 'I confirm that this tool may be run',
                  })}
                </Label>
              </div>
            </AlertDescription>
          </Alert>
        ) : null}

        <Card>
          <CardHeader className="flex flex-row items-center justify-between space-y-0">
            <div>
              <CardTitle className="text-base">{t('inputData')}</CardTitle>
              <CardDescription>
                {inputMode === 'form' ? t('formView') : t('rawJson')}
              </CardDescription>
            </div>
            <div className="flex gap-2 text-sm">
              <Button
                type="button"
                variant={inputMode === 'form' ? 'default' : 'outline'}
                size="sm"
                onClick={() => setInputMode('form')}
              >
                {t('formView')}
              </Button>
              <Button
                type="button"
                variant={inputMode === 'json' ? 'default' : 'outline'}
                size="sm"
                onClick={() => setInputMode('json')}
              >
                {t('rawJson')}
              </Button>
            </div>
          </CardHeader>
          <CardContent>
            {inputMode === 'form' ? (
              <JsonSchemaForm
                schema={normalizedInputSchema}
                onSubmit={handleExecute}
                isSubmitting={isPending}
                disabled={needsApproval && !confirmed}
                className="space-y-6"
              />
            ) : (
              <div className="space-y-3">
                <Textarea
                  rows={14}
                  value={rawInput}
                  onChange={(event) => setRawInput(event.target.value)}
                />
                <div className="flex justify-end">
                  <Button
                    onClick={() => handleExecute()}
                    disabled={isPending || (needsApproval && !confirmed)}
                    data-test="mcp-tool-execute"
                  >
                    {isPending ? t('executing') : t('executeButton')}
                  </Button>
                </div>
              </div>
            )}
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <CardTitle>{t('result')}</CardTitle>
            {result?.duration ? (
              <CardDescription>
                {t('executionTime')}: {result.duration}ms
              </CardDescription>
            ) : null}
          </CardHeader>
          <CardContent className="space-y-3">
            {result?.outcome.kind === 'unknown' ? (
              <Alert variant="destructive" data-test="mcp-tool-outcome-unknown">
                <AlertTitle>
                  {t('outcomeUnknownTitle', {
                    defaultValue: 'The outcome is not known',
                  })}
                </AlertTitle>
                <AlertDescription>
                  {t('outcomeUnknownDescription', {
                    defaultValue:
                      'The call did not come back with an answer, so the tool may have run. Check the system behind the server before you run it again.',
                  })}
                  {result.outcome.error ? ` (${result.outcome.error})` : ''}
                </AlertDescription>
              </Alert>
            ) : null}

            {error ? (
              <Alert variant="destructive" data-test="mcp-tool-execution-error">
                <AlertTitle>{t('executionError')}</AlertTitle>
                <AlertDescription>{error}</AlertDescription>
              </Alert>
            ) : null}

            {result?.outcome.kind === 'succeeded' &&
            result.outcome.result !== undefined &&
            result.outcome.result !== null ? (
              <pre
                className="bg-muted max-h-[min(70vh,720px)] overflow-auto rounded-md p-4 text-xs"
                data-test="mcp-tool-result"
              >
                {JSON.stringify(result.outcome.result, null, 2)}
              </pre>
            ) : !error && result?.outcome.kind !== 'unknown' ? (
              <p className="text-muted-foreground text-sm">{t('noResult')}</p>
            ) : null}
          </CardContent>
        </Card>
      </div>

      <Card>
        <CardHeader>
          <CardTitle>{t('inputSchema')}</CardTitle>
          <CardDescription>{inputSchemaDescription}</CardDescription>
        </CardHeader>
        <CardContent className="space-y-4">
          {hasInputFields ? (
            <div className="space-y-3">
              {inputProperties.map(([key, schemaNode]) => {
                const node = normalizeJsonSchema(schemaNode);
                const fieldRequired =
                  normalizedInputSchema.required?.includes(key);
                return (
                  <div key={key} className="rounded-md border p-4">
                    <div className="flex flex-wrap items-center gap-2 text-sm font-medium">
                      <span>{key}</span>
                      <Badge variant="outline">{node.type ?? 'any'}</Badge>
                      {fieldRequired && (
                        <Badge variant="destructive">
                          {t('requiredField')}
                        </Badge>
                      )}
                    </div>
                    {node.description ? (
                      <p className="text-muted-foreground mt-2 text-sm">
                        {node.description}
                      </p>
                    ) : null}
                  </div>
                );
              })}
            </div>
          ) : null}

          <details className="rounded-md border p-4">
            <summary className="cursor-pointer text-sm font-medium">
              {t('viewRawSchema', { defaultValue: 'View raw schema' })}
            </summary>
            {inputSchemaIsTrivial ? (
              <p className="text-muted-foreground mt-3 text-sm">
                {t('schemaNotAdvertisedInputHint')}
              </p>
            ) : null}
            <pre className="bg-muted mt-3 max-h-80 overflow-auto rounded p-4 text-xs">
              {inputSchemaString}
            </pre>
          </details>
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle>{t('outputSchema')}</CardTitle>
          <CardDescription>
            {t('outputSchemaDescription', {
              defaultValue: 'Reference of the tool output.',
            })}
          </CardDescription>
        </CardHeader>
        <CardContent className="space-y-4">
          {!tool.output_schema || outputSchemaIsTrivial ? (
            <div className="text-muted-foreground space-y-2 text-sm">
              <p>{t('schemaNotAdvertisedOutput')}</p>
              {outputSchemaIsTrivial && tool.output_schema ? (
                <p>{t('schemaNotAdvertisedOutputHint')}</p>
              ) : null}
            </div>
          ) : (
            <pre className="bg-muted max-h-80 overflow-auto rounded p-4 text-xs">
              {outputSchemaString}
            </pre>
          )}
        </CardContent>
      </Card>
    </div>
  );
}
