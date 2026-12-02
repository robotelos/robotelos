'use client';

import { isActionRefusal } from '~/lib/action-refusal';
import { useEffect, useTransition } from 'react';
import { Button } from '~/components/ui/button';
import { useRouter } from 'next/navigation';
import { Card } from '~/components/ui/card';
import { zodResolver } from '@hookform/resolvers/zod';
import { Form, FormControl, FormDescription, FormField, FormItem, FormLabel } from '~/components/ui/form';
import { type FieldErrors, type Resolver, type SubmitHandler, useForm, useWatch } from 'react-hook-form';
import { FormMessage } from '~/components/app/form-message';
import { useTranslation } from 'react-i18next';
import { Input } from '~/components/ui/input';
import { toast } from 'sonner';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '~/components/ui/select';
import pathsConfig from '~/config/paths.config';
import { Textarea } from '~/components/ui/textarea';
import { useWorkspacePath } from '~/workspace/[account]/_lib/use-workspace-path';
import { CreateMcpConnectionSchema } from '../../_lib/schema/mcp-connection.schema';
import { createMcpServerAction } from '../../_lib/server/mcp-server-actions';

type ConnectServerFormData = {
  name: string;
  title: string;
  description: string;
  url: string;
  transport_type: 'streamable_http' | 'sse';
  environment_name: 'dev' | 'stg' | 'prod' | 'all';
  auth_type: 'none' | 'api_key' | 'oauth2' | 'basic_auth';
  api_key?: string;
  header_name?: string;
  username?: string;
  password?: string;
};

export function CreateServerForm({ account }: { account: string }) {
  const { t } = useTranslation('mcp');
  const router = useRouter();
  const [pending, startTransition] = useTransition();
  const workspaceMcpPath = useWorkspacePath(pathsConfig.app.workspaceMcp);

  const form = useForm<ConnectServerFormData>({
    resolver: zodResolver(
      CreateMcpConnectionSchema,
    ) as Resolver<ConnectServerFormData>,
    mode: 'onChange',
    defaultValues: {
      name: '',
      title: '',
      description: '',
      url: '',
      transport_type: 'streamable_http',
      environment_name: 'prod',
      auth_type: 'none',
      api_key: '',
      header_name: '',
      username: '',
      password: '',
    },
  });

  useEffect(() => {
    const handleEscape = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        router.push(workspaceMcpPath);
      }
    };

    window.addEventListener('keydown', handleEscape);
    return () => window.removeEventListener('keydown', handleEscape);
  }, [router, workspaceMcpPath]);

  const authType = useWatch({
    control: form.control,
    name: 'auth_type',
  });

  const onInvalid = (errors: FieldErrors<ConnectServerFormData>) => {
    const firstMessage =
      Object.values(errors)
        .map((error) => error?.message)
        .find((message) => typeof message === 'string' && message.length > 0) ??
      t('connectValidationFailed', {
        defaultValue: 'Fix the highlighted fields before connecting.',
      });
    toast.error(firstMessage);
  };

  const onSubmit: SubmitHandler<ConnectServerFormData> = (data) => {
    startTransition(async () => {
      try {
        const common = {
          name: data.name,
          title: data.title || undefined,
          description: data.description || undefined,
          url: data.url,
          transport_type: data.transport_type,
          environment_name: data.environment_name,
        };

        const payload =
          data.auth_type === 'api_key'
            ? {
                ...common,
                auth_type: 'api_key' as const,
                api_key: data.api_key ?? '',
                header_name: data.header_name || undefined,
              }
            : data.auth_type === 'basic_auth'
              ? {
                  ...common,
                  auth_type: 'basic_auth' as const,
                  username: data.username ?? '',
                  password: data.password ?? '',
                }
              : {
                  ...common,
                  auth_type: 'none' as const,
                };

        const result = await createMcpServerAction(account, payload);
        // A refusal comes back as data (a thrown message is masked in
        // production builds): show it on its field when it names one.
        if (isActionRefusal(result)) {
          for (const [field, message] of Object.entries(result.fields ?? {})) {
            form.setError(field as keyof ConnectServerFormData, { message });
          }
          toast.error(result.message);
          return;
        }

        if (result.sync.ok) {
          toast.success(
            t('serverConnected', {
              defaultValue: 'MCP server saved and tools synced',
            }),
          );
        } else {
          // The server exists; its tools can be synced again from the list.
          toast.warning(
            t('serverSavedSyncFailed', {
              defaultValue:
                'MCP server saved, but its tools could not be synced: {{message}}',
              message: result.sync.message,
            }),
          );
        }
        router.push(`${workspaceMcpPath}?tab=servers`);
      } catch (error) {
        const message =
          error instanceof Error
            ? error.message
            : t('connectError', { defaultValue: 'Failed to connect server' });
        toast.error(message);
      }
    });
  };

  return (
    <Form {...form}>
      <form
        onSubmit={form.handleSubmit(onSubmit, onInvalid)}
        className="flex flex-col gap-6"
      >
        <div className="flex flex-wrap justify-end gap-2">
          <Button
            type="submit"
            disabled={pending}
            data-test="mcp-connect-submit"
          >
            {pending
              ? t('connecting', { defaultValue: 'Connecting...' })
              : t('connect', { defaultValue: 'Connect' })}
          </Button>
        </div>

        <Card className="p-6">
          <h3 className="mb-4 text-lg font-semibold">
            {t('serverDetails', { defaultValue: 'Server Details' })}
          </h3>

          <div className="space-y-4">
            <FormField
              control={form.control}
              name="name"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('serverName')}</FormLabel>
                  <FormControl>
                    <Input
                      {...field}
                      data-test="mcp-server-name"
                      placeholder={t('serverNamePlaceholder')}
                    />
                  </FormControl>
                  <FormDescription>
                    {t('serverNameDescription')}
                  </FormDescription>
                  <FormMessage />
                </FormItem>
              )}
            />

            <FormField
              control={form.control}
              name="title"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('serverTitle')}</FormLabel>
                  <FormControl>
                    <Input
                      {...field}
                      value={field.value ?? ''}
                      placeholder={t('serverTitlePlaceholder')}
                    />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />

            <div className="grid gap-4 md:grid-cols-2">
              <FormField
                control={form.control}
                name="environment_name"
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>Environment</FormLabel>
                    <Select onValueChange={field.onChange} value={field.value}>
                      <FormControl>
                        <SelectTrigger className="w-full" data-test="mcp-server-environment">
                          <SelectValue placeholder="Select environment" />
                        </SelectTrigger>
                      </FormControl>
                      <SelectContent>
                        <SelectItem value="prod">Production</SelectItem>
                        <SelectItem value="stg">Staging</SelectItem>
                        <SelectItem value="dev">Development</SelectItem>
                        <SelectItem value="all">All environments</SelectItem>
                      </SelectContent>
                    </Select>
                    <FormDescription>
                      The environment this address serves. All environments is the
                      default address, used by every environment that has none of
                      its own; more addresses are added per environment later.
                    </FormDescription>
                    <FormMessage />
                  </FormItem>
                )}
              />
              <FormField
                control={form.control}
                name="transport_type"
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t('transportType')}</FormLabel>
                    <Select
                      onValueChange={field.onChange}
                      value={field.value ?? 'streamable_http'}
                    >
                      <FormControl>
                        <SelectTrigger className="w-full">
                          <SelectValue />
                        </SelectTrigger>
                      </FormControl>
                      <SelectContent>
                        <SelectItem value="streamable_http">
                          {t('transportHttp', { defaultValue: 'HTTP' })}
                        </SelectItem>
                        <SelectItem value="sse">
                          {t('transportSse', { defaultValue: 'SSE' })}
                        </SelectItem>
                      </SelectContent>
                    </Select>
                    <FormMessage />
                  </FormItem>
                )}
              />
            </div>

            <FormField
              control={form.control}
              name="auth_type"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>
                    {t('authType', { defaultValue: 'Auth Type' })}
                  </FormLabel>
                  <Select
                    onValueChange={field.onChange}
                    value={field.value ?? 'none'}
                  >
                    <FormControl>
                      <SelectTrigger className="w-full" data-test="mcp-connection-auth-type">
                        <SelectValue />
                      </SelectTrigger>
                    </FormControl>
                    <SelectContent data-test="mcp-connection-auth-menu">
                      {/* Per-user OAuth connections come with their own slice. */}
                      <SelectItem value="oauth2" disabled>
                        {t('authOAuth2', { defaultValue: 'OAuth 2.0' })}
                        <span className="text-muted-foreground ml-2 text-xs">
                          {t('authOAuth2Soon', {
                            defaultValue: '(comes with the OAuth connections)',
                          })}
                        </span>
                      </SelectItem>
                      <SelectItem value="api_key">
                        {t('authApiKey', { defaultValue: 'API Key' })}
                      </SelectItem>
                      <SelectItem value="basic_auth">
                        {t('authBasic', { defaultValue: 'Basic Auth' })}
                      </SelectItem>
                      <SelectItem
                        value="none"
                        data-test="mcp-connection-auth-none"
                      >
                        {t('authNone', { defaultValue: 'None' })}
                      </SelectItem>
                    </SelectContent>
                  </Select>
                  <FormMessage />
                </FormItem>
              )}
            />

            <FormField
              control={form.control}
              name="url"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('serverUrl')}</FormLabel>
                  <FormControl>
                    <Input
                      {...field}
                      data-test="mcp-server-url"
                      type="url"
                      placeholder="https://mcp-server.example.com"
                    />
                  </FormControl>
                  <FormDescription>{t('serverUrlDescription')}</FormDescription>
                  <FormMessage />
                </FormItem>
              )}
            />

            <FormField
              control={form.control}
              name="description"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('serverDescription')}</FormLabel>
                  <FormControl>
                    <Textarea
                      {...field}
                      value={field.value ?? ''}
                      placeholder={t('serverDescriptionPlaceholder')}
                      rows={3}
                    />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
          </div>
        </Card>

        <Card className="p-6">
          <h3 className="mb-4 text-lg font-semibold">
            {authType === 'api_key'
                ? t('apiKeySetup', { defaultValue: 'API Key Setup' })
                : authType === 'basic_auth'
                  ? t('basicAuthSetup', { defaultValue: 'Basic Auth Setup' })
                  : t('noAuthSetup', { defaultValue: 'No Authentication' })}
          </h3>

          <div className="space-y-4">
            {authType === 'api_key' ? (
              <div className="grid gap-4 md:grid-cols-2">
                <FormField
                  control={form.control}
                  name="api_key"
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>
                        {t('apiKey', { defaultValue: 'API Key' })}
                      </FormLabel>
                      <FormControl>
                        <Input
                          {...field}
                          value={field.value ?? ''}
                          type="password"
                          placeholder={t('apiKeyPlaceholder', {
                            defaultValue: 'Enter API key',
                          })}
                        />
                      </FormControl>
                      <FormMessage />
                    </FormItem>
                  )}
                />
                <FormField
                  control={form.control}
                  name="header_name"
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>
                        {t('headerName', { defaultValue: 'Header Name' })}
                      </FormLabel>
                      <FormControl>
                        <Input
                          {...field}
                          value={field.value ?? ''}
                          placeholder="Authorization"
                        />
                      </FormControl>
                      <FormDescription>
                        {t('headerNameDescription', {
                          defaultValue:
                            'Defaults to Authorization. For Authorization headers, Bearer is prepended automatically when needed.',
                        })}
                      </FormDescription>
                      <FormMessage />
                    </FormItem>
                  )}
                />
              </div>
            ) : null}

            {authType === 'basic_auth' ? (
              <div className="grid gap-4 md:grid-cols-2">
                <FormField
                  control={form.control}
                  name="username"
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>
                        {t('username', { defaultValue: 'Username' })}
                      </FormLabel>
                      <FormControl>
                        <Input
                          {...field}
                          value={field.value ?? ''}
                          placeholder={t('usernamePlaceholder', {
                            defaultValue: 'Username',
                          })}
                        />
                      </FormControl>
                      <FormMessage />
                    </FormItem>
                  )}
                />
                <FormField
                  control={form.control}
                  name="password"
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>
                        {t('password', { defaultValue: 'Password' })}
                      </FormLabel>
                      <FormControl>
                        <Input
                          {...field}
                          value={field.value ?? ''}
                          type="password"
                          placeholder={t('passwordPlaceholder', {
                            defaultValue: 'Password',
                          })}
                        />
                      </FormControl>
                      <FormMessage />
                    </FormItem>
                  )}
                />
              </div>
            ) : null}

            {authType === 'none' ? (
              <p className="text-sm text-muted-foreground">
                {t('noAuthDescription', {
                  defaultValue:
                    'No credentials are required. The tools are discovered right after the server is saved.',
                })}
              </p>
            ) : null}
          </div>
        </Card>
      </form>
    </Form>
  );
}
