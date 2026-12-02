'use client';

import { useState } from 'react';

import { useTranslation } from 'react-i18next';

import { Button } from '~/components/ui/button';
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '~/components/ui/card';
import { Input } from '~/components/ui/input';
import { Label } from '~/components/ui/label';
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '~/components/ui/select';
import { Switch } from '~/components/ui/switch';
import { Textarea } from '~/components/ui/textarea';

import {
  AiModelAuthStrategySchema,
  AiModelProviderSchema,
} from '../_lib/schema/ai-model.schema';

type GatewayProviderOption = 'none' | 'vercel' | 'powerproxy' | 'custom';

interface ModelFormProps {
  initialData?: Partial<ModelFormData>;
  onSubmit: (data: ModelFormData) => Promise<void>;
  isSubmitting: boolean;
}

interface ModelFormData {
  name: string;
  provider: string;
  model_id: string;
  auth_strategy: string;
  auth_config: Record<string, unknown> & {
    region?: string;
    json?: string;
  };
  is_active: boolean;
}

export function ModelForm({
  initialData,
  onSubmit,
  isSubmitting,
}: ModelFormProps) {
  const { t } = useTranslation('models');
  const [formData, setFormData] = useState({
    name: initialData?.name || '',
    provider: initialData?.provider || 'openai',
    model_id: initialData?.model_id || '',
    auth_strategy: initialData?.auth_strategy || 'api_key',
    auth_config: initialData?.auth_config || {},
    is_active: initialData?.is_active ?? true,
  });
  const [showApiKey, setShowApiKey] = useState(false);
  const [showGatewayKey, setShowGatewayKey] = useState(false);

  const gatewayProvider = (() => {
    const config = formData.auth_config || {};
    const providerValue =
      (config.gatewayProvider as GatewayProviderOption | undefined) ||
      (config.gateway_provider as GatewayProviderOption | undefined);
    if (providerValue) {
      return providerValue;
    }
    if (config.gatewayId || config.gateway_id) {
      return 'vercel';
    }
    if (config.gatewayUrl || config.gateway_url || config.gatewayBaseUrl) {
      return 'custom';
    }
    return 'none';
  })();

  // Map database field names to form field names for auth config
  const getAuthConfigValue = (key: string) => {
    const config = formData.auth_config;
    if (!config) return '';

    const snakeKey = key.replace(/([a-z0-9])([A-Z])/g, '$1_$2').toLowerCase();

    const value = config[key] ?? config[snakeKey];
    return typeof value === 'string' || typeof value === 'number'
      ? String(value)
      : '';
  };

  const handleInputChange = (e: React.ChangeEvent<HTMLInputElement>) => {
    const { name, value } = e.target;
    setFormData((prev) => ({ ...prev, [name]: value }));
  };

  const handleAuthConfigChange = (
    key: string,
    value: string,
    options?: { removeIfEmpty?: boolean },
  ) => {
    setFormData((prev) => {
      const nextConfig = { ...(prev.auth_config || {}) } as Record<
        string,
        unknown
      >;
      if (options?.removeIfEmpty && (!value || value.trim() === '')) {
        delete nextConfig[key];
      } else {
        nextConfig[key] = value;
      }
      return {
        ...prev,
        auth_config: nextConfig,
      };
    });
  };

  const handleGatewayProviderChange = (value: GatewayProviderOption) => {
    setFormData((prev) => {
      const nextConfig = { ...(prev.auth_config || {}) } as Record<
        string,
        unknown
      >;
      delete nextConfig.gatewayProvider;
      delete nextConfig.gateway_provider;
      if (value === 'none') {
        delete nextConfig.gatewayId;
        delete nextConfig.gateway_id;
        delete nextConfig.gatewayApiKey;
        delete nextConfig.gatewayApiKeyLabel;
        delete nextConfig.gatewayUrl;
        delete nextConfig.gateway_url;
        delete nextConfig.gatewayBaseUrl;
        delete nextConfig.gatewayAuthHeader;
        delete nextConfig.gateway_auth_header;
      } else {
        nextConfig.gatewayProvider = value;
      }
      return {
        ...prev,
        auth_config: nextConfig,
      };
    });
  };

  const handleSubmit = (e: React.FormEvent) => {
    e.preventDefault();
    onSubmit(formData);
  };

  const showProviderApiKeyInput =
    gatewayProvider === 'none' || formData.provider === 'azure';
  const providerApiKeyOptional =
    gatewayProvider !== 'none' && formData.provider !== 'azure';
  const requiresGatewayApiKey = gatewayProvider !== 'none';

  return (
    <form onSubmit={handleSubmit} className="space-y-6">
      <Card>
        <CardHeader>
          <CardTitle>{initialData ? t('editModel') : t('addModel')}</CardTitle>
          <CardDescription>{t('modelDescription')}</CardDescription>
        </CardHeader>
        <CardContent className="space-y-4">
          <div className="grid grid-cols-2 gap-4">
            <div className="space-y-2">
              <Label htmlFor="name">{t('name')}</Label>
              <Input
                id="name"
                name="name"
                value={formData.name}
                onChange={handleInputChange}
                placeholder="e.g. My OpenAI GPT-4o"
                required
              />
            </div>
            <div className="space-y-2">
              <Label htmlFor="provider">{t('provider')}</Label>
              <Select
                value={formData.provider}
                onValueChange={(value) =>
                  setFormData((prev) => ({ ...prev, provider: value }))
                }
              >
                <SelectTrigger className="w-full" id="provider">
                  <SelectValue placeholder="Select provider" />
                </SelectTrigger>
                <SelectContent>
                  {AiModelProviderSchema.options.map((opt) => (
                    <SelectItem key={opt} value={opt}>
                      {opt.charAt(0).toUpperCase() + opt.slice(1)}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
          </div>

          <div className="grid grid-cols-2 gap-4">
            <div className="space-y-2">
              <Label htmlFor="model_id">{t('modelId')}</Label>
              <Input
                id="model_id"
                name="model_id"
                value={formData.model_id}
                onChange={handleInputChange}
                placeholder="e.g. gpt-4o"
                required
              />
            </div>
            <div className="space-y-2">
              <Label htmlFor="auth_strategy">{t('authStrategy')}</Label>
              <Select
                value={formData.auth_strategy}
                onValueChange={(value) =>
                  setFormData((prev) => ({ ...prev, auth_strategy: value }))
                }
              >
                <SelectTrigger className="w-full" id="auth_strategy">
                  <SelectValue placeholder="Select strategy" />
                </SelectTrigger>
                <SelectContent>
                  {AiModelAuthStrategySchema.options.map((opt) => (
                    <SelectItem key={opt} value={opt}>
                      {opt.replace('_', ' ').charAt(0).toUpperCase() +
                        opt.replace('_', ' ').slice(1)}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
          </div>

          <div className="flex items-center space-x-2 py-2">
            <Switch
              id="is_active"
              checked={formData.is_active}
              onCheckedChange={(checked) =>
                setFormData((prev) => ({ ...prev, is_active: checked }))
              }
            />
            <Label htmlFor="is_active">{t('isActive')}</Label>
          </div>
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle>{t('authConfiguration')}</CardTitle>
          <CardDescription>{t('authConfigDescription')}</CardDescription>
        </CardHeader>
        <CardContent className="space-y-4">
          {formData.auth_strategy === 'api_key' && (
            <div className="space-y-2">
              {showProviderApiKeyInput && (
                <div className="space-y-2">
                  <Label htmlFor="apiKey">{t('apiKey')}</Label>
                  <div className="relative">
                    <Input
                      id="apiKey"
                      type={showApiKey ? 'text' : 'password'}
                      value={getAuthConfigValue('apiKey')}
                      onChange={(e) =>
                        handleAuthConfigChange('apiKey', e.target.value, {
                          removeIfEmpty: providerApiKeyOptional,
                        })
                      }
                      placeholder="sk-..."
                      required={!providerApiKeyOptional}
                      className="pr-20"
                    />
                    <Button
                      type="button"
                      variant="ghost"
                      size="sm"
                      className="absolute top-1/2 right-1 -translate-y-1/2 text-xs"
                      onClick={() => setShowApiKey((prev) => !prev)}
                    >
                      {showApiKey
                        ? t('hide', { defaultValue: 'Hide' })
                        : t('show', { defaultValue: 'Show' })}
                    </Button>
                  </div>
                  {providerApiKeyOptional && (
                    <p className="text-xs text-muted-foreground">
                      {t('apiKeyOptionalHint')}
                    </p>
                  )}
                </div>
              )}
              {formData.provider === 'azure' && (
                <>
                  <Label htmlFor="endpoint" className="mt-4 block">
                    {t('endpoint')}
                  </Label>
                  <Input
                    id="endpoint"
                    value={getAuthConfigValue('endpoint')}
                    onChange={(e) =>
                      handleAuthConfigChange('endpoint', e.target.value)
                    }
                    placeholder="https://..."
                    required
                  />
                  <Label htmlFor="deploymentName" className="mt-4 block">
                    {t('deploymentName')}
                  </Label>
                  <Input
                    id="deploymentName"
                    value={getAuthConfigValue('deploymentName')}
                    onChange={(e) =>
                      handleAuthConfigChange('deploymentName', e.target.value)
                    }
                    placeholder="my-deployment"
                    required
                  />
                  <Label htmlFor="apiVersion" className="mt-4 block">
                    {t('apiVersion')}
                  </Label>
                  <Input
                    id="apiVersion"
                    value={getAuthConfigValue('apiVersion')}
                    onChange={(e) =>
                      handleAuthConfigChange('apiVersion', e.target.value)
                    }
                    placeholder="2024-02-15-preview"
                  />
                </>
              )}
            </div>
          )}

          {formData.auth_strategy === 'iam' && (
            <div className="grid grid-cols-2 gap-4">
              <div className="space-y-2">
                <Label htmlFor="accessKey">{t('accessKey')}</Label>
                <Input
                  id="accessKey"
                  value={getAuthConfigValue('accessKey')}
                  onChange={(e) =>
                    handleAuthConfigChange('accessKey', e.target.value)
                  }
                  placeholder="AKIA..."
                  required
                />
              </div>
              <div className="space-y-2">
                <Label htmlFor="secretKey">{t('secretKey')}</Label>
                <Input
                  id="secretKey"
                  type="password"
                  value={getAuthConfigValue('secretKey')}
                  onChange={(e) =>
                    handleAuthConfigChange('secretKey', e.target.value)
                  }
                  placeholder="SECRET..."
                  required
                />
              </div>
              {formData.provider === 'aws' && (
                <div className="col-span-2 space-y-2">
                  <Label htmlFor="region">{t('region')}</Label>
                  <Input
                    id="region"
                    value={formData.auth_config.region || ''}
                    onChange={(e) =>
                      handleAuthConfigChange('region', e.target.value)
                    }
                    placeholder="us-east-1"
                    required
                  />
                </div>
              )}
            </div>
          )}

          {/* Add more strategy fields as needed */}
          {formData.auth_strategy === 'service_account' && (
            <div className="space-y-2">
              <Label htmlFor="serviceAccountJson">
                {t('serviceAccountJson')}
              </Label>
              <Textarea
                id="serviceAccountJson"
                value={formData.auth_config.json || ''}
                onChange={(e) => handleAuthConfigChange('json', e.target.value)}
                placeholder='{ "type": "service_account", ... }'
                rows={10}
                required
              />
            </div>
          )}
          {/* Gateway Configuration */}
          <div className="space-y-4 border-t pt-4">
            <div>
              <h4 className="text-sm font-medium">
                {t('gatewaySectionTitle')}
              </h4>
              <p className="text-sm text-muted-foreground">
                {t('gatewaySectionDescription')}
              </p>
            </div>

            <div className="space-y-2">
              <Label htmlFor="gatewayProviderSelect">
                {t('gatewayProvider')}
              </Label>
              <Select
                value={gatewayProvider}
                onValueChange={(value) =>
                  handleGatewayProviderChange(value as GatewayProviderOption)
                }
              >
                <SelectTrigger className="w-full" id="gatewayProviderSelect">
                  <SelectValue placeholder={t('gatewayProviderNone')} />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="none">
                    {t('gatewayProviderNone')}
                  </SelectItem>
                  <SelectItem value="vercel">
                    {t('gatewayProviderVercel')}
                  </SelectItem>
                  <SelectItem value="powerproxy">
                    {t('gatewayProviderPowerproxy')}
                  </SelectItem>
                  <SelectItem value="custom">
                    {t('gatewayProviderCustom')}
                  </SelectItem>
                </SelectContent>
              </Select>
            </div>

            {gatewayProvider === 'vercel' && (
              <div className="grid grid-cols-2 gap-4">
                <div className="space-y-2">
                  <Label htmlFor="gatewayId">{t('gatewayId')}</Label>
                  <Input
                    id="gatewayId"
                    value={getAuthConfigValue('gatewayId')}
                    onChange={(e) =>
                      handleAuthConfigChange('gatewayId', e.target.value, {
                        removeIfEmpty: true,
                      })
                    }
                    placeholder="my-gateway-slug"
                  />
                </div>
                <div className="space-y-2">
                  <Label htmlFor="gatewayApiKey">{t('gatewayApiKey')}</Label>
                  <div className="relative">
                    <Input
                      id="gatewayApiKey"
                      type={showGatewayKey ? 'text' : 'password'}
                      value={getAuthConfigValue('gatewayApiKey')}
                      onChange={(e) =>
                        handleAuthConfigChange(
                          'gatewayApiKey',
                          e.target.value,
                          { removeIfEmpty: false },
                        )
                      }
                      placeholder="Bearer..."
                      className="pr-20"
                      required={requiresGatewayApiKey}
                    />
                    <Button
                      type="button"
                      variant="ghost"
                      size="sm"
                      className="absolute top-1/2 right-1 -translate-y-1/2 text-xs"
                      onClick={() => setShowGatewayKey((prev) => !prev)}
                    >
                      {showGatewayKey
                        ? t('hide', { defaultValue: 'Hide' })
                        : t('show', { defaultValue: 'Show' })}
                    </Button>
                  </div>
                </div>
              </div>
            )}

            {['powerproxy', 'custom'].includes(gatewayProvider) && (
              <div className="grid grid-cols-1 gap-4 md:grid-cols-2">
                <div className="space-y-2 md:col-span-2">
                  <Label htmlFor="gatewayUrl">{t('gatewayUrl')}</Label>
                  <Input
                    id="gatewayUrl"
                    type="url"
                    value={
                      getAuthConfigValue('gatewayUrl') ||
                      getAuthConfigValue('gateway_url') ||
                      ''
                    }
                    onChange={(e) =>
                      handleAuthConfigChange('gatewayUrl', e.target.value, {
                        removeIfEmpty: true,
                      })
                    }
                    placeholder={t('gatewayUrlPlaceholder')}
                  />
                </div>
                <div className="space-y-2">
                  <Label htmlFor="genericGatewayKey">
                    {t('genericGatewayApiKey')}
                  </Label>
                  <div className="relative">
                    <Input
                      id="genericGatewayKey"
                      type={showGatewayKey ? 'text' : 'password'}
                      value={getAuthConfigValue('gatewayApiKey')}
                      onChange={(e) =>
                        handleAuthConfigChange(
                          'gatewayApiKey',
                          e.target.value,
                          { removeIfEmpty: false },
                        )
                      }
                      placeholder="Bearer..."
                      className="pr-20"
                      required={requiresGatewayApiKey}
                    />
                    <Button
                      type="button"
                      variant="ghost"
                      size="sm"
                      className="absolute top-1/2 right-1 -translate-y-1/2 text-xs"
                      onClick={() => setShowGatewayKey((prev) => !prev)}
                    >
                      {showGatewayKey
                        ? t('hide', { defaultValue: 'Hide' })
                        : t('show', { defaultValue: 'Show' })}
                    </Button>
                  </div>
                </div>
                <div className="space-y-2">
                  <Label htmlFor="gatewayAuthHeader">
                    {t('gatewayAuthHeader')}
                  </Label>
                  <Input
                    id="gatewayAuthHeader"
                    value={
                      getAuthConfigValue('gatewayAuthHeader') || 'Authorization'
                    }
                    onChange={(e) =>
                      handleAuthConfigChange(
                        'gatewayAuthHeader',
                        e.target.value,
                        { removeIfEmpty: true },
                      )
                    }
                    placeholder={t('gatewayAuthHeaderPlaceholder')}
                  />
                </div>
              </div>
            )}

            <p className="text-xs text-muted-foreground">
              {t('gatewayInstructions')}
            </p>
          </div>
        </CardContent>
      </Card>

      <div className="flex justify-end gap-2">
        <Button type="submit" disabled={isSubmitting}>
          {isSubmitting ? t('saving') : t('save')}
        </Button>
      </div>
    </form>
  );
}
