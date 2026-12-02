'use client';

import type { AgentReleaseComparisonResult } from '@robotelos/application/agent-release-comparison';

import { Card, CardContent, CardHeader, CardTitle } from '~/components/ui/card';
import { Trans } from '~/components/app/trans';

import { ArrayDiffViewer } from '~/components/comparison/array-diff-viewer';
import { DiffSummaryCard } from '~/components/comparison/diff-summary-card';
import { TextDiffViewer } from '~/components/comparison/text-diff-viewer';
import { VersionComparisonHeader } from '~/components/comparison/version-comparison-header';

interface AgentComparisonViewProps {
  comparison: AgentReleaseComparisonResult;
}

export function AgentComparisonView({ comparison }: AgentComparisonViewProps) {
  const { version1, version2, diff } = comparison;

  const headerV1 = {
    version: version1.version,
    status: version1.status,
    createdAt: version1.createdAt,
  };
  const headerV2 = {
    version: version2.version,
    status: version2.status,
    createdAt: version2.createdAt,
  };

  const interruptHas = hasObjectDiffChanges(diff.interruptOn);
  const configurationHas = hasObjectDiffChanges(diff.configuration);
  const promptsHaveChanges = hasArrayDiffChanges(diff.prompts);
  const skillsHaveChanges = hasArrayDiffChanges(diff.skills);
  const resourcesHaveChanges = hasArrayDiffChanges(diff.resources);
  const toolsHaveChanges = hasArrayDiffChanges(diff.tools);
  const subagentsHaveChanges = hasArrayDiffChanges(diff.subagents);

  return (
    <div className="space-y-6" data-test="agent-comparison-view">
      <VersionComparisonHeader noun="Release" version1={headerV1} version2={headerV2} />

      <DiffSummaryCard
        summary={diff.summary}
        type="agent"
        details={[
          {
            label: 'prompt',
            added: diff.prompts.added.length,
            removed: diff.prompts.removed.length,
            modified: diff.prompts.modified.length,
          },
          {
            label: 'skill',
            added: diff.skills.added.length,
            removed: diff.skills.removed.length,
          },
          {
            label: 'resource',
            added: diff.resources.added.length,
            removed: diff.resources.removed.length,
            modified: diff.resources.modified.length,
          },
          {
            label: 'tool',
            added: diff.tools.added.length,
            removed: diff.tools.removed.length,
            modified: diff.tools.modified.length,
          },
          {
            label: 'subagent',
            added: diff.subagents.added.length,
            removed: diff.subagents.removed.length,
            modified: diff.subagents.modified.length,
          },
        ]}
      />

      {(diff.aiModel ||
        diff.temperature ||
        diff.maxSteps ||
        diff.maxOutputTokens) && (
        <Card>
          <CardHeader>
            <CardTitle>
              <Trans i18nKey="agent:compareRuntimeSettings" />
            </CardTitle>
          </CardHeader>
          <CardContent className="space-y-3 text-sm">
            {diff.aiModel && (
              <div className="flex flex-wrap gap-2">
                <span className="text-muted-foreground font-medium">
                  <Trans i18nKey="agent:model" />:
                </span>
                <span className="line-through">{diff.aiModel.old}</span>
                <span>→</span>
                <span className="font-medium">{diff.aiModel.new}</span>
              </div>
            )}
            {diff.temperature && (
              <div className="flex flex-wrap gap-2">
                <span className="text-muted-foreground font-medium">
                  <Trans i18nKey="agent:temperature" />:
                </span>
                <span>{diff.temperature.old}</span>
                <span>→</span>
                <span className="font-medium">{diff.temperature.new}</span>
              </div>
            )}
            {diff.maxSteps && (
              <div className="flex flex-wrap gap-2">
                <span className="text-muted-foreground font-medium">
                  <Trans i18nKey="agent:maxSteps" />:
                </span>
                <span>{diff.maxSteps.old}</span>
                <span>→</span>
                <span className="font-medium">{diff.maxSteps.new}</span>
              </div>
            )}
            {diff.maxOutputTokens && (
              <div className="flex flex-wrap gap-2">
                <span className="text-muted-foreground font-medium">
                  <Trans i18nKey="agent:compareMaxOutputTokens" />:
                </span>
                <span>{String(diff.maxOutputTokens.old)}</span>
                <span>→</span>
                <span className="font-medium">
                  {String(diff.maxOutputTokens.new)}
                </span>
              </div>
            )}
          </CardContent>
        </Card>
      )}

      {configurationHas && (
        <Card>
          <CardHeader>
            <CardTitle>Configuration</CardTitle>
          </CardHeader>
          <CardContent>
            <ObjectDiffContent diff={diff.configuration} />
          </CardContent>
        </Card>
      )}

      {interruptHas && (
        <Card>
          <CardHeader>
            <CardTitle>
              <Trans i18nKey="agent:compareInterruptOn" />
            </CardTitle>
          </CardHeader>
          <CardContent className="space-y-4">
            <ObjectDiffContent diff={diff.interruptOn} />
          </CardContent>
        </Card>
      )}

      {promptsHaveChanges && (
        <Card>
          <CardHeader>
            <CardTitle>
              <Trans i18nKey="agent:comparePrompts" />
            </CardTitle>
          </CardHeader>
          <CardContent className="space-y-6">
            {diff.prompts.modified.map((change) => (
              <div
                className="space-y-3"
                key={`${change.old.id}-${change.new.id}`}
              >
                <div>
                  <div className="font-medium">{change.new.name}</div>
                  <div className="text-xs text-muted-foreground">
                    prompt
                    {change.old.version != null && change.new.version != null
                      ? ` · v${change.old.version} → v${change.new.version}`
                      : ''}
                  </div>
                </div>
                <TextDiffViewer
                  oldText={change.old.content ?? ''}
                  newText={change.new.content ?? ''}
                  splitView={true}
                  oldFileName={
                    change.old.version != null
                      ? `v${change.old.version}`
                      : 'Old prompt'
                  }
                  newFileName={
                    change.new.version != null
                      ? `v${change.new.version}`
                      : 'New prompt'
                  }
                />
              </div>
            ))}

            {(diff.prompts.added.length > 0 ||
              diff.prompts.removed.length > 0) && (
              <ArrayDiffViewer
                diff={withoutUnchanged(diff.prompts)}
                itemLabel="Prompt"
                renderItem={(p) => (
                  <div>
                    <div className="font-medium">{p.name}</div>
                    <div className="text-xs text-muted-foreground">
                      {p.type}
                      {p.version != null ? ` · v${p.version}` : ''}
                    </div>
                  </div>
                )}
              />
            )}
          </CardContent>
        </Card>
      )}

      {skillsHaveChanges && (
        <Card>
          <CardHeader>
            <CardTitle>
              <Trans i18nKey="agent:compareSkills" />
            </CardTitle>
          </CardHeader>
          <CardContent>
            <ArrayDiffViewer
              diff={withoutUnchanged(diff.skills)}
              itemLabel="Skill"
              renderItem={(s) => (
                <div>
                  <div className="font-medium">{s.name}</div>
                  <div className="text-xs text-muted-foreground">
                    {s.type}
                    {s.version != null ? ` · v${s.version}` : ''}
                  </div>
                </div>
              )}
            />
          </CardContent>
        </Card>
      )}

      {resourcesHaveChanges && (
        <Card>
          <CardHeader>
            <CardTitle>
              <Trans i18nKey="agent:compareResources" />
            </CardTitle>
          </CardHeader>
          <CardContent>
            <ArrayDiffViewer
              diff={withoutUnchanged(diff.resources)}
              itemLabel="Resource"
              renderItem={(r) => (
                <div>
                  <div className="font-medium">{r.name}</div>
                  <div className="text-xs text-muted-foreground">
                    {r.type}
                    {r.version != null ? ` · v${r.version}` : ''}
                  </div>
                </div>
              )}
            />
          </CardContent>
        </Card>
      )}

      {toolsHaveChanges && (
        <Card>
          <CardHeader>
            <CardTitle>MCP Tools</CardTitle>
          </CardHeader>
          <CardContent className="space-y-6">
            {diff.tools.modified.map((change) => (
              <div
                className="space-y-3"
                key={`${change.old.id}-${change.new.id}`}
              >
                <div>
                  <div className="font-medium">{change.new.name}</div>
                  <div className="text-xs text-muted-foreground">
                    tool
                    {change.old.version != null && change.new.version != null
                      ? ` · v${change.old.version} → v${change.new.version}`
                      : ''}
                  </div>
                </div>
                <TextDiffViewer
                  oldText={change.old.content ?? ''}
                  newText={change.new.content ?? ''}
                  splitView={true}
                  oldFileName={
                    change.old.version != null
                      ? `v${change.old.version}`
                      : 'Old tool'
                  }
                  newFileName={
                    change.new.version != null
                      ? `v${change.new.version}`
                      : 'New tool'
                  }
                />
              </div>
            ))}
            {(diff.tools.added.length > 0 || diff.tools.removed.length > 0) && (
              <ArrayDiffViewer
                diff={withoutUnchanged(diff.tools)}
                itemLabel="Tool"
                renderItem={(tool) => (
                  <div>
                    <div className="font-medium">{tool.name}</div>
                    <div className="text-xs text-muted-foreground">
                      MCP tool
                      {tool.version != null ? ` · v${tool.version}` : ''}
                    </div>
                  </div>
                )}
              />
            )}
          </CardContent>
        </Card>
      )}

      {subagentsHaveChanges && (
        <Card>
          <CardHeader>
            <CardTitle>
              <Trans i18nKey="agent:compareSubagents" />
            </CardTitle>
          </CardHeader>
          <CardContent>
            <ArrayDiffViewer
              diff={withoutUnchanged(diff.subagents)}
              itemLabel="Subagent"
              renderItem={(s) => (
                <div>
                  <div className="font-medium">{s.name}</div>
                  <div className="text-xs text-muted-foreground">
                    {s.type}
                    {s.version != null ? ` · v${s.version}` : ''}
                  </div>
                </div>
              )}
            />
          </CardContent>
        </Card>
      )}
    </div>
  );
}

type AgentArrayDiff = AgentReleaseComparisonResult['diff']['prompts'];
type AgentObjectDiff = AgentReleaseComparisonResult['diff']['configuration'];

function hasArrayDiffChanges(diff: AgentArrayDiff) {
  return (
    diff.added.length > 0 || diff.removed.length > 0 || diff.modified.length > 0
  );
}

function hasObjectDiffChanges(diff: AgentObjectDiff) {
  return (
    Object.keys(diff.added).length > 0 ||
    Object.keys(diff.removed).length > 0 ||
    Object.keys(diff.modified).length > 0
  );
}

function withoutUnchanged(diff: AgentArrayDiff): AgentArrayDiff {
  return {
    ...diff,
    unchanged: [],
  };
}

function ObjectDiffContent({ diff }: { diff: AgentObjectDiff }) {
  return (
    <div className="space-y-4">
      {Object.keys(diff.added).length > 0 && (
        <div className="space-y-2">
          <h4 className="text-sm font-medium text-green-600">
            <Trans i18nKey="agent:compareAddedKeys" />
          </h4>
          <ConfigurationEntries
            entries={Object.entries(diff.added).map(([key, value]) => ({
              key,
              newValue: value,
              status: 'added' as const,
            }))}
          />
        </div>
      )}
      {Object.keys(diff.removed).length > 0 && (
        <div className="space-y-2">
          <h4 className="text-sm font-medium text-red-600">
            <Trans i18nKey="agent:compareRemovedKeys" />
          </h4>
          <ConfigurationEntries
            entries={Object.entries(diff.removed).map(([key, value]) => ({
              key,
              oldValue: value,
              status: 'removed' as const,
            }))}
          />
        </div>
      )}
      {Object.keys(diff.modified).length > 0 && (
        <div className="space-y-2">
          <h4 className="text-sm font-medium text-amber-600">
            <Trans i18nKey="agent:compareModifiedKeys" />
          </h4>
          <ConfigurationEntries
            entries={Object.entries(diff.modified).map(([key, value]) => ({
              key,
              oldValue: value.old,
              newValue: value.new,
              status: 'modified' as const,
            }))}
          />
        </div>
      )}
    </div>
  );
}

type ConfigurationEntry = {
  key: string;
  oldValue?: unknown;
  newValue?: unknown;
  status: 'added' | 'removed' | 'modified';
};

function ConfigurationEntries({ entries }: { entries: ConfigurationEntry[] }) {
  return (
    <div className="space-y-3">
      {entries.map((entry) => (
        <ConfigurationEntryView entry={entry} key={entry.key} />
      ))}
    </div>
  );
}

function ConfigurationEntryView({ entry }: { entry: ConfigurationEntry }) {
  if (entry.key === 'guardrails_config') {
    return <GuardrailsConfigurationChange entry={entry} />;
  }

  return (
    <div className="rounded-md border p-3 text-sm">
      <div className="font-medium">{formatConfigurationKey(entry.key)}</div>
      <div className="text-muted-foreground mt-1">
        {describeConfigurationStatus(entry.status)}
      </div>
      <ValueChange oldValue={entry.oldValue} newValue={entry.newValue} />
    </div>
  );
}

function GuardrailsConfigurationChange({
  entry,
}: {
  entry: ConfigurationEntry;
}) {
  const oldGuardrails = parseGuardrailsConfig(entry.oldValue);
  const newGuardrails = parseGuardrailsConfig(entry.newValue);
  const inputChanges = compareGuardrailList(
    oldGuardrails.input,
    newGuardrails.input,
  );
  const outputChanges = compareGuardrailList(
    oldGuardrails.output,
    newGuardrails.output,
  );
  const totalAdded = inputChanges.added.length + outputChanges.added.length;
  const totalRemoved =
    inputChanges.removed.length + outputChanges.removed.length;
  const totalModified =
    inputChanges.modified.length + outputChanges.modified.length;
  const provenance = describeGuardrailProvenance([
    ...inputChanges.added,
    ...outputChanges.added,
    ...inputChanges.removed,
    ...outputChanges.removed,
    ...inputChanges.modified.map((change) => change.new),
    ...outputChanges.modified.map((change) => change.new),
  ]);

  return (
    <div className="rounded-md border p-3 text-sm">
      <div className="font-medium">Guardrails</div>
      <div className="text-muted-foreground mt-1">
        {formatGuardrailSummary({ totalAdded, totalRemoved, totalModified })}
      </div>
      {provenance && (
        <div className="mt-3 rounded-md border border-primary/30 bg-primary/10 p-3 text-xs">
          <div className="font-medium text-primary">
            Where this came from
          </div>
          <div className="text-muted-foreground mt-1">{provenance}</div>
        </div>
      )}
      <div className="mt-3 space-y-3">
        <GuardrailBoundaryChanges boundary="Input" changes={inputChanges} />
        <GuardrailBoundaryChanges boundary="Output" changes={outputChanges} />
      </div>
    </div>
  );
}

type GuardrailConfig = {
  input: GuardrailRule[];
  output: GuardrailRule[];
};

type GuardrailRule = {
  id: string;
  name: string;
  kind?: string;
  strategy?: string;
  enabled?: boolean;
  config?: Record<string, unknown>;
};

type GuardrailListDiff = {
  added: GuardrailRule[];
  removed: GuardrailRule[];
  modified: Array<{ old: GuardrailRule; new: GuardrailRule }>;
};

function GuardrailBoundaryChanges({
  boundary,
  changes,
}: {
  boundary: string;
  changes: GuardrailListDiff;
}) {
  const hasChanges =
    changes.added.length > 0 ||
    changes.removed.length > 0 ||
    changes.modified.length > 0;

  if (!hasChanges) {
    return null;
  }

  return (
    <div className="space-y-2">
      <div className="text-muted-foreground text-xs font-medium uppercase">
        {boundary}
      </div>
      {changes.added.map((rule) => (
        <GuardrailRuleRow kind="added" rule={rule} key={`added-${rule.id}`} />
      ))}
      {changes.removed.map((rule) => (
        <GuardrailRuleRow
          kind="removed"
          rule={rule}
          key={`removed-${rule.id}`}
        />
      ))}
      {changes.modified.map((change) => (
        <GuardrailRuleRow
          kind="modified"
          rule={change.new}
          previousRule={change.old}
          key={`modified-${change.new.id}`}
        />
      ))}
    </div>
  );
}

function GuardrailRuleRow({
  kind,
  rule,
  previousRule,
}: {
  kind: 'added' | 'removed' | 'modified';
  rule: GuardrailRule;
  previousRule?: GuardrailRule;
}) {
  return (
    <div className="bg-muted/40 rounded-md p-3">
      <div className="flex flex-wrap items-center gap-2">
        <span className={statusBadgeClassName(kind)}>
          {kind === 'added'
            ? 'Added'
            : kind === 'removed'
              ? 'Removed'
              : 'Changed'}
        </span>
        <span className="font-medium">{rule.name}</span>
      </div>
      <div className="text-muted-foreground mt-1 flex flex-wrap gap-x-3 gap-y-1 text-xs">
        {rule.kind && <span>{formatConfigurationKey(rule.kind)}</span>}
        {rule.strategy && <span>Strategy: {rule.strategy}</span>}
        <span>{rule.enabled === false ? 'Disabled' : 'Enabled'}</span>
        {getConfigSource(rule) && <span>{getConfigSource(rule)}</span>}
        {getRuntimeProfileFromRule(rule) && (
          <span>
            Profile: {formatConfigurationKey(getRuntimeProfileFromRule(rule)!)}
          </span>
        )}
      </div>
      <div className="text-muted-foreground mt-2 text-xs">
        {describeGuardrailRule(rule)}
      </div>
      {previousRule && (
        <details className="mt-2 text-xs">
          <summary className="text-muted-foreground cursor-pointer">
            View changed guardrail details
          </summary>
          <pre className="bg-background mt-2 overflow-auto rounded border p-2">
            {JSON.stringify({ old: previousRule, new: rule }, null, 2)}
          </pre>
        </details>
      )}
    </div>
  );
}

function ValueChange({
  oldValue,
  newValue,
}: {
  oldValue?: unknown;
  newValue?: unknown;
}) {
  if (oldValue === undefined) {
    return <ValueBlock label="New value" value={newValue} />;
  }

  if (newValue === undefined) {
    return <ValueBlock label="Previous value" value={oldValue} />;
  }

  return (
    <div className="mt-3 grid gap-3 md:grid-cols-2">
      <ValueBlock label="Previous" value={oldValue} />
      <ValueBlock label="Current" value={newValue} />
    </div>
  );
}

function ValueBlock({ label, value }: { label: string; value: unknown }) {
  const primitive = formatPrimitiveValue(value);

  if (primitive != null) {
    return (
      <div className="bg-muted/40 rounded-md p-2 text-sm">
        <div className="text-xs text-muted-foreground">{label}</div>
        <div className="mt-1 font-medium">{primitive}</div>
      </div>
    );
  }

  return (
    <details className="bg-muted/40 rounded-md p-2 text-xs">
      <summary className="text-muted-foreground cursor-pointer">
        {label}: view structured value
      </summary>
      <pre className="mt-2 overflow-auto rounded border p-2">
        {JSON.stringify(value, null, 2)}
      </pre>
    </details>
  );
}

function parseGuardrailsConfig(value: unknown): GuardrailConfig {
  const record = asRecord(value);

  return {
    input: parseGuardrailRules(record?.input),
    output: parseGuardrailRules(record?.output),
  };
}

function parseGuardrailRules(value: unknown): GuardrailRule[] {
  if (!Array.isArray(value)) {
    return [];
  }

  return value.reduce<GuardrailRule[]>((rules, item) => {
    const record = asRecord(item);

    if (!record) {
      return rules;
    }

    const rule: GuardrailRule = {
      id: String(record.id ?? record.name ?? JSON.stringify(record)),
      name: String(record.name ?? record.id ?? 'Guardrail'),
    };

    if (typeof record.kind === 'string') {
      rule.kind = record.kind;
    }

    if (typeof record.strategy === 'string') {
      rule.strategy = record.strategy;
    }

    if (typeof record.enabled === 'boolean') {
      rule.enabled = record.enabled;
    }

    const config = asRecord(record.config);

    if (config) {
      rule.config = config;
    }

    rules.push(rule);

    return rules;
  }, []);
}

function compareGuardrailList(
  oldRules: GuardrailRule[],
  newRules: GuardrailRule[],
): GuardrailListDiff {
  const oldById = new Map(oldRules.map((rule) => [rule.id, rule]));
  const newById = new Map(newRules.map((rule) => [rule.id, rule]));

  return {
    added: newRules.filter((rule) => !oldById.has(rule.id)),
    removed: oldRules.filter((rule) => !newById.has(rule.id)),
    modified: newRules
      .map((rule) => {
        const oldRule = oldById.get(rule.id);

        if (!oldRule || JSON.stringify(oldRule) === JSON.stringify(rule)) {
          return null;
        }

        return { old: oldRule, new: rule };
      })
      .filter(
        (change): change is { old: GuardrailRule; new: GuardrailRule } =>
          change != null,
      ),
  };
}

function formatGuardrailSummary({
  totalAdded,
  totalRemoved,
  totalModified,
}: {
  totalAdded: number;
  totalRemoved: number;
  totalModified: number;
}) {
  const parts = [
    totalAdded > 0 ? `${totalAdded} added` : null,
    totalRemoved > 0 ? `${totalRemoved} removed` : null,
    totalModified > 0 ? `${totalModified} changed` : null,
  ].filter(Boolean);

  return parts.length > 0
    ? `Runtime safety policy changed: ${parts.join(', ')}.`
    : 'Runtime safety policy changed.';
}

function describeGuardrailRule(rule: GuardrailRule) {
  const presets = Array.isArray(rule.config?.presets)
    ? rule.config.presets.map(String).join(', ')
    : null;

  if (rule.kind === 'unicode_normalizer') {
    return 'Normalizes text before the model sees it, for example trimming whitespace or removing control characters.';
  }

  if (rule.kind === 'regex_filter' && rule.strategy === 'redact') {
    return presets
      ? `Redacts matching ${presets} patterns.`
      : 'Redacts matching patterns.';
  }

  if (rule.strategy) {
    return `Applies the ${rule.strategy} strategy.`;
  }

  return 'Applies a runtime guardrail rule.';
}

function getConfigSource(rule: GuardrailRule) {
  return rule.config?.source === 'runtime_profile_default'
    ? 'Runtime profile default'
    : null;
}

function describeGuardrailProvenance(rules: GuardrailRule[]) {
  const runtimeProfileDefaultRules = rules.filter(
    (rule) => rule.config?.source === 'runtime_profile_default',
  );

  if (runtimeProfileDefaultRules.length === 0) {
    return null;
  }

  const profiles = [
    ...new Set(
      runtimeProfileDefaultRules
        .map((rule) => getRuntimeProfileFromRule(rule))
        .filter((profile): profile is string => Boolean(profile)),
    ),
  ];
  const profileText =
    profiles.length > 0
      ? `${profiles.map(formatConfigurationKey).join(', ')} runtime profile`
      : 'the selected runtime profile';
  const allRuntimeProfileDefaults =
    runtimeProfileDefaultRules.length === rules.length;

  if (allRuntimeProfileDefaults) {
    return `These guardrails were generated from ${profileText} defaults. They were not added as manual guardrail rules. This usually means the newer release saved the selected runtime profile's built-in guardrails into the agent configuration.`;
  }

  return `Some changed guardrails came from ${profileText} defaults. Runtime-profile defaults are generated safety processors rather than manually authored guardrail rules.`;
}

function getRuntimeProfileFromRule(rule: GuardrailRule) {
  const [, profile] = rule.id.split(':');

  return rule.id.startsWith('profile-default:') && profile ? profile : null;
}

function describeConfigurationStatus(status: ConfigurationEntry['status']) {
  if (status === 'added') {
    return 'This setting was added in the newer release.';
  }

  if (status === 'removed') {
    return 'This setting was removed in the newer release.';
  }

  return 'This setting changed between the two releases.';
}

function formatConfigurationKey(key: string) {
  return key
    .replace(/_/g, ' ')
    .replace(/\b\w/g, (letter) => letter.toUpperCase());
}

function formatPrimitiveValue(value: unknown) {
  if (
    typeof value === 'string' ||
    typeof value === 'number' ||
    typeof value === 'boolean'
  ) {
    return String(value);
  }

  if (value == null) {
    return 'Not set';
  }

  return null;
}

function statusBadgeClassName(kind: 'added' | 'removed' | 'modified') {
  const base = 'rounded px-1.5 py-0.5 text-xs font-medium';

  if (kind === 'added') {
    return `${base} bg-green-100 text-green-800 dark:bg-green-950 dark:text-green-200`;
  }

  if (kind === 'removed') {
    return `${base} bg-red-100 text-red-800 dark:bg-red-950 dark:text-red-200`;
  }

  return `${base} bg-amber-100 text-amber-800 dark:bg-amber-950 dark:text-amber-200`;
}

function asRecord(value: unknown): Record<string, unknown> | null {
  return value && typeof value === 'object' && !Array.isArray(value)
    ? (value as Record<string, unknown>)
    : null;
}
