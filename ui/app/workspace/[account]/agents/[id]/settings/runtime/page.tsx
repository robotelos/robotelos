import { createI18nServerInstance } from '~/lib/i18n/i18n.server';
import { AgentForm } from '~/workspace/[account]/agent/_components/agent-form';
import { loadAgent } from '~/workspace/[account]/agent/_lib/server/load-agent';
import { loadAgentSelections } from '~/workspace/[account]/agent/_lib/server/load-agent-selections';
import { loadSelectableVoices } from '~/workspace/[account]/agent/_lib/server/load-selectable-voices';

import { AgentSectionHeading } from '../../_components/agent-section-heading';

/**
 * Settings › Runtime (#1881): how the agent runs — channels and voice, memory
 * and reasoning, operations and budget. Every page of an agent loads the same
 * saved state, so the changes collected across pages (#1880) are saved as one.
 */
export default async function AgentRuntimeSettingsPage(props: {
  params: Promise<{ account: string; id: string }>;
}) {
  const { account, id } = await props.params;
  const [i18n, configuration, selections, selectableVoices] = await Promise.all([
    createI18nServerInstance(),
    loadAgent(account, id),
    loadAgentSelections(account, id),
    loadSelectableVoices(account),
  ]);

  return (
    <div className="space-y-4">
      <AgentSectionHeading
        title={i18n.t('agent:sections.items.runtime')}
        description={i18n.t('agent:sections.descriptions.runtime')}
      />
      <AgentForm
        section="runtime"
        configuration={configuration}
        initialSelections={selections}
        selectableVoices={selectableVoices}
        platformVoiceDefaults={{
          sttModel: process.env.LIVEKIT_STT_MODEL ?? 'elevenlabs/scribe_v2_realtime',
          ttsModel: process.env.LIVEKIT_TTS_MODEL ?? 'elevenlabs/eleven_turbo_v2_5',
          ttsVoice: process.env.LIVEKIT_TTS_VOICE ?? 'Xb7hH8MSUJpSbSDYk0k2',
        }}
      />
    </div>
  );
}
