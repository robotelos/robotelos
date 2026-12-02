'use client';

import { z } from 'zod';
import { useEffect } from 'react';
import { Alert, AlertDescription } from '~/components/ui/alert';
import { useRouter } from 'next/navigation';
import { Button } from '~/components/ui/button';
import { zodResolver } from '@hookform/resolvers/zod';
import { Card } from '~/components/ui/card';
import { type Resolver, useForm, useWatch } from 'react-hook-form';
import { Form, FormControl, FormDescription, FormField, FormItem, FormLabel } from '~/components/ui/form';
import { useTranslation } from 'react-i18next';
import { FormMessage } from '~/components/app/form-message';
import pathsConfig from '~/config/paths.config';
import { Input } from '~/components/ui/input';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '~/components/ui/select';
import { Switch } from '~/components/ui/switch';
import { Textarea } from '~/components/ui/textarea';
import { useWorkspacePath } from '~/workspace/[account]/_lib/use-workspace-path';
import { ConflictDialog } from '~/components/app/conflict-dialog';
import { useOptimisticLocking } from '../../../../../hooks/use-optimistic-locking';
import type { McpServerDetail } from '../../_lib/mcp-wire';
import { UpdateMcpServerSchema } from '../../_lib/schema/mcp-server.schema';
import { updateMcpServerAction } from '../../_lib/server/mcp-server-actions';

type UpdateServerFormData = z.infer<typeof UpdateMcpServerSchema>;

interface EditServerFormProps {
  /** The account of the page URL; the save works in it. */
  account: string;
  server: McpServerDetail;
}

export function EditServerForm({ account, server }: EditServerFormProps) {
  const { t } = useTranslation('mcp');
  const router = useRouter();
  const workspaceMcpPath = useWorkspacePath(pathsConfig.app.workspaceMcp);

  const form = useForm<UpdateServerFormData>({
    resolver: zodResolver(
      UpdateMcpServerSchema,
    ) as Resolver<UpdateServerFormData>,
    defaultValues: {
      name: server.name,
      title: server.title,
      description: server.description,
      url: server.url,
      transport_type: server.transport_type,
      auth_type: server.auth_type,
      // The secret is never returned: the fields stay empty and an empty
      // field keeps the stored one.
      api_key: '',
      header_name: server.header_name,
      username: server.username,
      password: '',
      forward_user_token: server.forward_user_token,
    },
  });

  // Optimistic locking hook: the save names the version the form was built
  // on, and a server that has moved on comes back as a conflict to resolve.
  const {
    handleSave,
    isPending: pending,
    conflict,
    showConflictDialog,
    setShowConflictDialog,
    handleForceSave,
    handleCancel,
    handleRefresh,
  } = useOptimisticLocking({
    onSave: async (data: UpdateServerFormData, forceSave = false) =>
      updateMcpServerAction(
        account,
        server.id,
        { ...data, forward_user_token: data.forward_user_token ?? false },
        server.version,
        forceSave,
        server.binding_environment,
      ),
    onSuccess: () => {
      router.push(`${workspaceMcpPath}?tab=servers`);
    },
    onSuccessMessage: t('serverUpdated', {
      defaultValue: 'Server updated successfully',
    }),
    entityName: 'server',
  });

  // ESC key handler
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

  const onSubmit = (data: UpdateServerFormData) => {
    void handleSave(data).catch(() => {
      // The hook has shown the failure.
    });
  };

  return (
    <Form {...form}>
      <form
        onSubmit={form.handleSubmit(onSubmit)}
        className="flex flex-col gap-6"
      >
        {server.archived ? (
          <Alert>
            <AlertDescription>
              {t('serverArchivedNotice', {
                defaultValue:
                  'This server is disconnected: it is hidden and not called. Reconnect it from the list to use it again.',
              })}
            </AlertDescription>
          </Alert>
        ) : null}

        {/* Save Button */}
        <div className="justify-end flex">
          <Button type="submit" disabled={pending}>
            {pending
              ? t('common:saving', { defaultValue: 'Saving...' })
              : t('common:save', { defaultValue: 'Save' })}
          </Button>
        </div>

        {/* Basic Information */}
        <Card className="p-6">
          <h3 className="mb-4 text-lg font-semibold">Basic Information</h3>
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

        {/* Connection Details */}
        <Card className="p-6">
          <h3 className="mb-4 text-lg font-semibold">Connection Details</h3>
          <div className="space-y-4">
            <FormField
              control={form.control}
              name="url"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('serverUrl')}</FormLabel>
                  <FormControl>
                    <Input
                      {...field}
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
              name="transport_type"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('mcp:transportType')}</FormLabel>
                  <Select
                    onValueChange={field.onChange}
                    value={field.value ?? 'sse'}
                  >
                    <FormControl>
                      <SelectTrigger className="w-full">
                        <SelectValue
                          placeholder={t('mcp:selectTransportType')}
                        />
                      </SelectTrigger>
                    </FormControl>
                    <SelectContent>
                      <SelectItem value="sse">
                        {t('mcp:transportSse')}
                      </SelectItem>
                      <SelectItem value="streamable_http">
                        {t('mcp:transportHttp')}
                      </SelectItem>
                    </SelectContent>
                  </Select>
                  <FormMessage />
                </FormItem>
              )}
            />
          </div>
        </Card>

        {/* Authentication */}
        <Card className="p-6">
          <h3 className="mb-4 text-lg font-semibold">Authentication</h3>
          <div className="space-y-4">
            <FormField
              control={form.control}
              name="auth_type"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('authType')}</FormLabel>
                  <Select onValueChange={field.onChange} value={field.value}>
                    <FormControl>
                      <SelectTrigger className="w-full">
                        <SelectValue placeholder={t('selectAuthType')} />
                      </SelectTrigger>
                    </FormControl>
                    <SelectContent>
                      <SelectItem value="none">{t('authNone')}</SelectItem>
                      <SelectItem value="api_key">{t('authApiKey')}</SelectItem>
                      {/* Per-user OAuth connections come with their own slice. */}
                      <SelectItem value="oauth2" disabled>
                        {t('authOAuth2')}
                        <span className="text-muted-foreground ml-2 text-xs">
                          {t('authOAuth2Soon', {
                            defaultValue: '(comes with the OAuth connections)',
                          })}
                        </span>
                      </SelectItem>
                      <SelectItem value="basic_auth">
                        {t('authBasic')}
                      </SelectItem>
                    </SelectContent>
                  </Select>
                  <FormMessage />
                </FormItem>
              )}
            />

            {authType === 'api_key' && (
              <>
                <FormField
                  control={form.control}
                  name="api_key"
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t('apiKey')}</FormLabel>
                      <FormControl>
                        <Input
                          {...field}
                          value={field.value ?? ''}
                          type="password"
                          placeholder={
                            server.has_secret
                              ? t('maskedSecretPlaceholder')
                              : t('apiKeyPlaceholder')
                          }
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
                      <FormLabel>{t('headerName')}</FormLabel>
                      <FormControl>
                        <Input
                          {...field}
                          value={field.value ?? ''}
                          placeholder="Authorization"
                        />
                      </FormControl>
                      <FormMessage />
                    </FormItem>
                  )}
                />
              </>
            )}

            {authType === 'basic_auth' && (
              <>
                <FormField
                  control={form.control}
                  name="username"
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t('username')}</FormLabel>
                      <FormControl>
                        <Input
                          {...field}
                          value={field.value ?? ''}
                          placeholder={t('usernamePlaceholder')}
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
                      <FormLabel>{t('password')}</FormLabel>
                      <FormControl>
                        <Input
                          {...field}
                          value={field.value ?? ''}
                          type="password"
                          placeholder={
                            server.has_secret
                              ? t('maskedSecretPlaceholder')
                              : t('passwordPlaceholder')
                          }
                        />
                      </FormControl>
                      <FormMessage />
                    </FormItem>
                  )}
                />
              </>
            )}

            <FormField
              control={form.control}
              name="forward_user_token"
              render={({ field }) => (
                <FormItem className="flex flex-row items-center justify-between rounded-lg border p-3">
                  <div className="space-y-0.5">
                    <FormLabel>{t('forwardUserToken')}</FormLabel>
                    <FormDescription>
                      {t('forwardUserTokenDescription', {
                        defaultValue:
                          "Forward the authenticated user's token to this MCP server when executing tools.",
                      })}
                    </FormDescription>
                  </div>
                  <FormControl>
                    <Switch
                      checked={field.value ?? false}
                      onCheckedChange={field.onChange}
                    />
                  </FormControl>
                </FormItem>
              )}
            />
          </div>
        </Card>
      </form>

      {/* Conflict Dialog */}
      {conflict && (
        <ConflictDialog
          open={showConflictDialog}
          onOpenChange={setShowConflictDialog}
          conflictData={conflict}
          onForceSave={handleForceSave}
          onCancel={handleCancel}
          onRefresh={handleRefresh}
          isPending={pending}
        />
      )}
    </Form>
  );
}
