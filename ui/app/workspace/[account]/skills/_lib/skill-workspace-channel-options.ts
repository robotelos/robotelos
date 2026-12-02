import { AGENT_RUNTIME_CHANNELS } from '@robotelos/sdk';

export type SkillWorkspaceChannelRow = {
  channel_key: string;
  display_name: string;
  enabled: boolean;
  sort_order: number;
};

function humanizeChannelKey(id: string): string {
  if (id === 'ivr') {
    return 'IVR';
  }
  if (id === 'phone') {
    return 'Phone';
  }
  return id
    .split(/[-_]/)
    .map((p) => p.charAt(0).toUpperCase() + p.slice(1))
    .join(' ');
}

/**
 * Prefer `preferred` when it is an enabled workspace channel; otherwise first enabled row.
 * If the workspace catalog is empty, fall back to `preferred` or `web`.
 */
export function pickEnabledChannelKey(
  channels: SkillWorkspaceChannelRow[],
  preferred?: string | null,
): string {
  const enabled = channels
    .filter((c) => c.enabled)
    .sort(
      (a, b) =>
        a.sort_order - b.sort_order ||
        a.channel_key.localeCompare(b.channel_key),
    );
  if (preferred && enabled.some((c) => c.channel_key === preferred)) {
    return preferred;
  }
  if (enabled.length > 0) {
    return enabled[0]!.channel_key;
  }
  return preferred?.length ? preferred : 'web';
}

/**
 * Labels for the agent playground channel dropdown: workspace rows when present,
 * otherwise the default runtime channel catalog (seed list).
 */
export function buildPlaygroundChannelSelectOptions(
  workspaceChannels: SkillWorkspaceChannelRow[],
): Array<{ id: string; label: string }> {
  const enabled = workspaceChannels
    .filter((c) => c.enabled)
    .sort(
      (a, b) =>
        a.sort_order - b.sort_order ||
        a.channel_key.localeCompare(b.channel_key),
    );
  if (enabled.length > 0) {
    return enabled.map((c) => ({ id: c.channel_key, label: c.display_name }));
  }
  return AGENT_RUNTIME_CHANNELS.map((id) => ({
    id,
    label: humanizeChannelKey(id),
  }));
}

/**
 * Which channel keys to offer for skill authoring, aligned with modality:
 * - `text`: all enabled workspace channels except `ivr`
 * - `voice`: only `ivr` when present (the voice channel)
 * - `both`: all enabled channels
 */
export function skillChannelsForModality(
  modality: 'text' | 'voice' | 'both',
  channels: SkillWorkspaceChannelRow[],
): SkillWorkspaceChannelRow[] {
  const enabled = channels
    .filter((c) => c.enabled)
    .sort(
      (a, b) =>
        a.sort_order - b.sort_order ||
        a.channel_key.localeCompare(b.channel_key),
    );

  if (modality === 'voice') {
    return enabled.filter((c) => c.channel_key === 'ivr');
  }
  if (modality === 'text') {
    return enabled.filter((c) => c.channel_key !== 'ivr');
  }
  return enabled;
}
