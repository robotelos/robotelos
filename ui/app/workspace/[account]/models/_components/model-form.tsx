'use client';

import { useState } from 'react';

import {
  MODEL_CAPABILITIES,
  type ModelCapability,
  modelCapabilityLabel,
} from '@robotelos/domain/model-capabilities';
import { Plus, X } from 'lucide-react';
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

import { LabelsField } from '~/components/labels/labels-field';
import {
  parseLabelsInput,
  stringifyLabels,
} from '~/components/labels/labels-field.utils';

import { authStrategyForProvider } from '../_lib/model-form-state';
import {
  canonicalizeAuthConfigForSubmit,
  getAuthConfigStringValue,
  removeAuthConfigAliases,
} from '../_lib/model-auth-config';

export interface ModelFormData {
  name: string;
  provider:
    | 'openai'
    | 'azure'
    | 'anthropic'
    | 'google'
    | 'aws'
    | 'huggingface'
    | 'cohere'
    | 'ollama';
  model_id: string;
  auth_strategy: 'api_key' | 'iam' | 'service_account' | 'oauth' | 'none';
  auth_config: Record<string, unknown>;
  labels?: Record<string, string>;
  is_active: boolean;
  model_type: 'chat' | 'embedding' | 'image';
  /** Declared metadata — see packages/domain/src/model-capabilities. */
  context_window?: number | null;
  max_output_tokens?: number | null;
  capabilities: ModelCapability[];
}

interface ModelFormProps {
  initialData?: Partial<ModelFormData>;
  onSubmit: (data: ModelFormData) => Promise<void>;
  isSubmitting: boolean;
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
    labels: initialData?.labels || {},
    is_active: initialData?.is_active ?? true,
    model_type: initialData?.model_type || 'chat',
    context_window: initialData?.context_window ?? null,
    max_output_tokens: initialData?.max_output_tokens ?? null,
    capabilities: initialData?.capabilities ?? [],
  });
  const [labelsInput, setLabelsInput] = useState(
    stringifyLabels(initialData?.labels),
  );
  const [showApiKey, setShowApiKey] = useState(false);
  const [customHeaders, setCustomHeaders] = useState<
    Array<{ key: string; value: string }>
  >(() => {
    const headers = formData.auth_config?.headers || {};
    return Object.entries(headers).map(([key, value]) => ({
      key,
      value: value as string,
    }));
  });

  const getAuthConfigValue = (key: string) => {
    return getAuthConfigStringValue(formData.auth_config, key);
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
      const nextConfig = removeAuthConfigAliases(prev.auth_config || {}, key);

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

  const updateCustomHeaders = (
    updater: (
      prev: Array<{ key: string; value: string }>,
    ) => Array<{ key: string; value: string }>,
  ) => {
    setCustomHeaders((prev) => {
      const newHeaders = updater(prev);
      updateHeadersInAuthConfig(newHeaders);
      return newHeaders;
    });
  };

  const handleAddHeader = () => {
    updateCustomHeaders((prev) => [...prev, { key: '', value: '' }]);
  };

  const handleRemoveHeader = (index: number) => {
    updateCustomHeaders((prev) => prev.filter((_, i) => i !== index));
  };

  const handleHeaderChange = (
    index: number,
    field: 'key' | 'value',
    value: string,
  ) => {
    updateCustomHeaders((prev) =>
      prev.map((header, i) =>
        i === index ? { ...header, [field]: value } : header,
      ),
    );
  };

  const updateHeadersInAuthConfig = (
    headers: Array<{ key: string; value: string }>,
  ) => {
    const headersObj = headers
      .filter((h) => h.key.trim() !== '')
      .reduce((acc, h) => ({ ...acc, [h.key]: h.value }), {});

    setFormData((prev) => ({
      ...prev,
      auth_config: {
        ...prev.auth_config,
        headers: Object.keys(headersObj).length > 0 ? headersObj : undefined,
      },
    }));
  };

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    await onSubmit({
      ...formData,
      auth_config: canonicalizeAuthConfigForSubmit(formData.auth_config),
      labels: parseLabelsInput(labelsInput),
    });
  };

  return (
    <form onSubmit={handleSubmit} className="space-y-6">
      <Card>
        <CardHeader>
          <CardTitle>{t('basicInformation')}</CardTitle>
          <CardDescription>{t('basicInformationDescription')}</CardDescription>
        </CardHeader>
        <CardContent className="space-y-4">
          <div className="space-y-2">
            <Label htmlFor="name">{t('name')}</Label>
            <Input
              id="name"
              name="name"
              value={formData.name}
              onChange={handleInputChange}
              placeholder={t('namePlaceholder')}
              required
            />
          </div>

          <div className="grid grid-cols-2 gap-4">
            <div className="space-y-2">
              <Label htmlFor="provider">{t('provider')}</Label>
              <Select
                value={formData.provider}
                onValueChange={(value) =>
                  setFormData((prev) => ({
                    ...prev,
                    provider: value as ModelFormData['provider'],
                    auth_strategy: authStrategyForProvider(
                      value,
                      prev.auth_strategy,
                    ) as ModelFormData['auth_strategy'],
                  }))
                }
              >
                <SelectTrigger className="w-full" id="provider">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="openai">OpenAI</SelectItem>
                  <SelectItem value="azure">Azure OpenAI</SelectItem>
                  <SelectItem value="anthropic">Anthropic</SelectItem>
                  <SelectItem value="google">Google</SelectItem>
                  <SelectItem value="aws">AWS Bedrock</SelectItem>
                  <SelectItem value="cohere">Cohere</SelectItem>
                  <SelectItem value="ollama">Ollama</SelectItem>
                </SelectContent>
              </Select>
            </div>

            <div className="space-y-2">
              <Label htmlFor="model_id">{t('modelId')}</Label>
              <Input
                id="model_id"
                name="model_id"
                value={formData.model_id}
                onChange={handleInputChange}
                placeholder="gpt-4o"
                required
              />
            </div>
          </div>

          {/* Declared metadata. Optional throughout — a model whose limits the
              user does not know stays valid and simply renders without them. */}
          <div className="grid gap-4 md:grid-cols-2">
            <div className="space-y-2">
              <Label htmlFor="context_window">Context window</Label>
              <Input
                id="context_window"
                name="context_window"
                type="number"
                min={1}
                value={formData.context_window ?? ''}
                onChange={(e) =>
                  setFormData((prev) => ({
                    ...prev,
                    context_window:
                      e.target.value === '' ? null : Number(e.target.value),
                  }))
                }
                placeholder="200000"
              />
              <p className="text-xs text-muted-foreground">
                Total tokens accepted, context plus completion.
              </p>
            </div>

            <div className="space-y-2">
              <Label htmlFor="max_output_tokens">Max output tokens</Label>
              <Input
                id="max_output_tokens"
                name="max_output_tokens"
                type="number"
                min={1}
                value={formData.max_output_tokens ?? ''}
                onChange={(e) =>
                  setFormData((prev) => ({
                    ...prev,
                    max_output_tokens:
                      e.target.value === '' ? null : Number(e.target.value),
                  }))
                }
                placeholder="64000"
              />
              <p className="text-xs text-muted-foreground">
                Most tokens the model can produce in one response.
              </p>
            </div>
          </div>

          <div className="space-y-2">
            <Label>Capabilities</Label>
            <div className="flex flex-wrap gap-2">
              {MODEL_CAPABILITIES.map((capability) => {
                const selected = formData.capabilities.includes(capability);
                return (
                  <button
                    key={capability}
                    type="button"
                    aria-pressed={selected}
                    onClick={() =>
                      setFormData((prev) => ({
                        ...prev,
                        capabilities: selected
                          ? prev.capabilities.filter((c) => c !== capability)
                          : [...prev.capabilities, capability],
                      }))
                    }
                    className={
                      selected
                        ? 'bg-primary text-primary-foreground rounded-md border px-2 py-1 text-xs'
                        : 'bg-muted/40 text-muted-foreground hover:bg-muted rounded-md border px-2 py-1 text-xs'
                    }
                  >
                    {modelCapabilityLabel(capability)}
                  </button>
                );
              })}
            </div>
            <p className="text-xs text-muted-foreground">
              What this model supports. Vision gates whether images can be
              attached in chat.
            </p>
          </div>

          <div className="flex items-center gap-2">
            <Switch
              id="is_active"
              checked={formData.is_active}
              onCheckedChange={(checked) =>
                setFormData((prev) => ({ ...prev, is_active: checked }))
              }
            />
            <Label htmlFor="is_active">{t('isActive')}</Label>
          </div>

          <div className="space-y-2">
            <Label htmlFor="labels">Labels</Label>
            <LabelsField value={labelsInput} onChange={setLabelsInput} />
          </div>
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle>{t('authConfiguration')}</CardTitle>
          <CardDescription>{t('authConfigDescription')}</CardDescription>
        </CardHeader>
        <CardContent className="space-y-4">
          {/* Ollama needs no credential and no URL: the server address is gateway configuration. */}
          {formData.auth_strategy === 'none' && (
            <p className="text-sm text-muted-foreground" id="no-credential-note">
              {t('noCredentialNote')}
            </p>
          )}

          {/* API Key */}
          {formData.auth_strategy !== 'none' && (
            <div className="space-y-2">
              <Label htmlFor="apiKey">{t('apiKey')}</Label>
              <div className="relative">
                <Input
                  id="apiKey"
                  type={showApiKey ? 'text' : 'password'}
                  autoComplete="new-password"
                  value={getAuthConfigValue('apiKey')}
                  onChange={(e) =>
                    handleAuthConfigChange('apiKey', e.target.value)
                  }
                  placeholder={
                    initialData ? t('apiKeyKeep', { defaultValue: 'Leave empty to keep the stored key' }) : 'sk-...'
                  }
                  required={!initialData}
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
            </div>
          )}

          {/* Base URL (for proxies/gateways) */}
          {formData.provider !== 'ollama' && (
            <div className="space-y-2">
              <Label htmlFor="baseURL">{t('baseURL')}</Label>
              <Input
                id="baseURL"
                type="url"
                autoComplete="off"
                value={getAuthConfigValue('baseURL')}
                onChange={(e) =>
                  handleAuthConfigChange('baseURL', e.target.value, {
                    removeIfEmpty: true,
                  })
                }
                placeholder={
                  formData.provider === 'azure'
                    ? 'https://my-resource.openai.azure.com/openai/v1'
                    : 'https://gateway.example.com/v1'
                }
              />
              <p className="text-xs text-muted-foreground">
                {t('baseURLHint', {
                  defaultValue:
                    'Optional: Use to point to a proxy, gateway, or custom endpoint',
                })}
              </p>
            </div>
          )}

          {/* API mode (Chat Completions vs Responses) — only OpenAI/Azure expose
              both surfaces. The Responses API is required for reasoning models to
              stream their reasoning summary; Chat Completions discards it. */}
          {(formData.provider === 'azure' ||
            formData.provider === 'openai') && (
            <div className="space-y-2">
              <Label htmlFor="apiMode">
                {t('apiMode', { defaultValue: 'API mode' })}
              </Label>
              <Select
                value={getAuthConfigValue('apiMode') || 'chat'}
                onValueChange={(value) =>
                  handleAuthConfigChange('apiMode', value)
                }
              >
                <SelectTrigger className="w-full" id="apiMode">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="chat">
                    {t('apiModeChat', {
                      defaultValue: 'Chat Completions (default)',
                    })}
                  </SelectItem>
                  <SelectItem value="responses">
                    {t('apiModeResponses', { defaultValue: 'Responses API' })}
                  </SelectItem>
                </SelectContent>
              </Select>
              <p className="text-xs text-muted-foreground">
                {t('apiModeHint', {
                  defaultValue:
                    'Use the Responses API for reasoning models (GPT-5, o-series) so their reasoning summary is streamed. Chat Completions does not return reasoning summaries.',
                })}
              </p>
            </div>
          )}

          {/* Azure-specific fields */}
          {formData.provider === 'azure' && (
            <>
              <div className="space-y-2">
                <Label htmlFor="resourceName">{t('resourceName')}</Label>
                <Input
                  id="resourceName"
                  value={getAuthConfigValue('resourceName')}
                  onChange={(e) =>
                    handleAuthConfigChange('resourceName', e.target.value, {
                      removeIfEmpty: true,
                    })
                  }
                  placeholder="my-azure-resource"
                />
                <p className="text-xs text-muted-foreground">
                  {t('resourceNameHint', {
                    defaultValue: 'Used if Base URL is not provided',
                  })}
                </p>
              </div>

              <div className="space-y-2">
                <Label htmlFor="deploymentName">{t('deploymentName')}</Label>
                <Input
                  id="deploymentName"
                  value={getAuthConfigValue('deploymentName')}
                  onChange={(e) =>
                    handleAuthConfigChange('deploymentName', e.target.value, {
                      removeIfEmpty: true,
                    })
                  }
                  placeholder="gpt-4o-deployment"
                />
              </div>

              <div className="space-y-2">
                <Label htmlFor="apiVersion">{t('apiVersion')}</Label>
                <Input
                  id="apiVersion"
                  value={getAuthConfigValue('apiVersion')}
                  onChange={(e) =>
                    handleAuthConfigChange('apiVersion', e.target.value, {
                      removeIfEmpty: true,
                    })
                  }
                  placeholder="2024-02-15-preview"
                />
              </div>

              <div className="flex items-center gap-2">
                <Switch
                  id="useDeploymentBasedUrls"
                  checked={
                    getAuthConfigValue('useDeploymentBasedUrls') !== 'false'
                  }
                  onCheckedChange={(checked) =>
                    handleAuthConfigChange(
                      'useDeploymentBasedUrls',
                      checked.toString(),
                    )
                  }
                />
                <Label htmlFor="useDeploymentBasedUrls">
                  {t('useDeploymentBasedUrls')}
                </Label>
              </div>
            </>
          )}

          {/* OpenAI-specific fields */}
          {formData.provider === 'openai' && (
            <>
              <div className="space-y-2">
                <Label htmlFor="organization">{t('organization')}</Label>
                <Input
                  id="organization"
                  value={getAuthConfigValue('organization')}
                  onChange={(e) =>
                    handleAuthConfigChange('organization', e.target.value, {
                      removeIfEmpty: true,
                    })
                  }
                  placeholder="org-..."
                />
              </div>

              <div className="space-y-2">
                <Label htmlFor="project">{t('project')}</Label>
                <Input
                  id="project"
                  value={getAuthConfigValue('project')}
                  onChange={(e) =>
                    handleAuthConfigChange('project', e.target.value, {
                      removeIfEmpty: true,
                    })
                  }
                  placeholder="proj-..."
                />
              </div>
            </>
          )}

          {/* Custom Headers */}
          <div className="space-y-2 border-t pt-4">
            <div className="flex items-center justify-between">
              <div>
                <Label>{t('customHeaders')}</Label>
                <p className="text-xs text-muted-foreground">
                  {t('customHeadersHint', {
                    defaultValue:
                      'Add custom headers for gateway authentication',
                  })}
                </p>
              </div>
              <Button
                type="button"
                variant="outline"
                size="sm"
                onClick={handleAddHeader}
              >
                <Plus className="mr-1 h-4 w-4" />
                {t('addHeader', { defaultValue: 'Add Header' })}
              </Button>
            </div>

            {customHeaders.length > 0 && (
              <div className="space-y-2">
                {customHeaders.map((header, index) => (
                  <div key={index} className="flex gap-2">
                    <Input
                      placeholder="Header-Name"
                      value={header.key}
                      onChange={(e) =>
                        handleHeaderChange(index, 'key', e.target.value)
                      }
                      className="flex-1"
                    />
                    <Input
                      placeholder="value"
                      value={header.value}
                      onChange={(e) =>
                        handleHeaderChange(index, 'value', e.target.value)
                      }
                      className="flex-1"
                    />
                    <Button
                      type="button"
                      variant="ghost"
                      size="icon"
                      onClick={() => handleRemoveHeader(index)}
                    >
                      <X className="size-4" />
                    </Button>
                  </div>
                ))}
              </div>
            )}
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
