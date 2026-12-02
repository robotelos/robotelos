// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

'use client';

import { useState, useEffect } from 'react';

import { useParams } from 'next/navigation';

// Icon of the picker trigger button.
import { ChevronDown } from 'lucide-react';

import { useTranslation } from 'react-i18next';

// The picker parts of the component library (not this wrapper).
import { ModelSelector as ModelPicker, ModelSelectorContent, ModelSelectorEmpty, ModelSelectorGroup, ModelSelectorInput, ModelSelectorItem, ModelSelectorList, ModelSelectorLogo, ModelSelectorName, ModelSelectorTrigger } from '~/components/app/model-selector';

import { Button } from '~/components/ui/button';

// Server action that lists the models the account may use.
import { loadActiveModelsAction } from '~/workspace/[account]/agents/_lib/server/actions/load-active-models';

import { selectableVersionId } from './model-selector-version';

type AIModel = {
  id: string;
  /** Id of the current model version snapshot; this is the value a form stores. */
  current_version_id: string | null;
  name: string;
  provider: string;
  model_id: string;
  is_active: boolean;
};

type ModelSelectorProps = {
  selectedModelId?: string;
  /** Called with the version id of the picked model, not the model id. */
  onModelChange: (modelId: string, modelInfo: AIModel) => void;
  className?: string;
};

const FALLBACK_PROVIDER = 'Other';

function groupByProvider(models: AIModel[]): [string, AIModel[]][] {
  const groups = new Map<string, AIModel[]>();

  for (const model of models) {
    const key = model.provider || FALLBACK_PROVIDER;
    groups.set(key, [...(groups.get(key) ?? []), model]);
  }

  return [...groups];
}

export function ModelSelector({ selectedModelId, onModelChange, className }: ModelSelectorProps) {
  useTranslation('models');

  const { account } = useParams<{ account: string }>();
  const [models, setModels] = useState<AIModel[]>([]);
  const [loading, setLoading] = useState(true);
  const [failure, setFailure] = useState<string | null>(null);
  const [isOpen, setIsOpen] = useState(false);

  useEffect(() => {
    const load = async () => {
      try {
        const loaded = await loadActiveModelsAction(account);
        setModels([...loaded].sort((a, b) => a.name.localeCompare(b.name)));
      } catch {
        setFailure('Failed to load models');
      } finally {
        setLoading(false);
      }
    };

    void load();
    // Loaded once when the selector mounts.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  // A form may hold either the version id or the model id.
  const current = models.find(
    (m) => m.current_version_id === selectedModelId || m.id === selectedModelId,
  );

  // The list item value is the model id; the form receives the version id.
  const pick = (modelId: string) => {
    const model = models.find((m) => m.id === modelId);
    const versionId = model ? selectableVersionId(model) : null;

    if (model && versionId) {
      onModelChange(versionId, model);
      setIsOpen(false);
    }
  };

  const triggerLabel = current ? current.name : loading ? 'Loading models...' : 'Select a model';

  let listBody;
  if (loading) {
    listBody = <ModelSelectorEmpty>Loading models...</ModelSelectorEmpty>;
  } else if (failure) {
    listBody = <ModelSelectorEmpty>Error loading models</ModelSelectorEmpty>;
  } else if (models.length === 0) {
    listBody = <ModelSelectorEmpty>No models available</ModelSelectorEmpty>;
  } else {
    listBody = groupByProvider(models).map(([provider, members]) => (
      <ModelSelectorGroup key={provider} heading={provider}>
        {members.map((model) => (
          <ModelSelectorItem
            key={model.id}
            value={model.id}
            keywords={[model.name, model.provider, model.model_id]}
            disabled={!selectableVersionId(model)}
            onSelect={pick}
          >
            <ModelSelectorLogo provider={model.provider.toLowerCase()} />
            <ModelSelectorName>{model.name}</ModelSelectorName>
            <div className="text-muted-foreground ml-auto text-xs">{model.model_id}</div>
          </ModelSelectorItem>
        ))}
      </ModelSelectorGroup>
    ));
  }

  return (
    <div className="space-y-2">
      <label className="text-sm font-medium">Model</label>

      <ModelPicker open={isOpen} onOpenChange={setIsOpen}>
        <ModelSelectorTrigger asChild>
          <Button
            variant="outline"
            className={`w-full justify-between ${className}`}
            disabled={loading || models.length === 0}
            onClick={() => setIsOpen(!isOpen)}
          >
            <span className="truncate">{triggerLabel}</span>
            <ChevronDown className="h-4 w-4 shrink-0 opacity-50" />
          </Button>
        </ModelSelectorTrigger>

        <ModelSelectorContent className="w-[400px]">
          <ModelSelectorInput placeholder="Search models..." />
          <ModelSelectorList>{listBody}</ModelSelectorList>
        </ModelSelectorContent>
      </ModelPicker>

      {current && (
        <div className="text-xs text-muted-foreground">
          <div>Provider: {current.provider}</div>
          <div>Model: {current.model_id}</div>
        </div>
      )}
      {failure && <p className="text-xs text-red-500">{failure}</p>}
      {!loading && !failure && models.length === 0 && (
        <p className="text-xs text-muted-foreground">
          No active models found. Please configure a model first.
        </p>
      )}
    </div>
  );
}
