'use client';

import type { FieldErrors, UseFormRegister } from 'react-hook-form';
import { z } from 'zod';

import { EditSkillFormSchema } from '../_lib/schema/edit-skill-form.schema';
import { skillChannelsForModality } from '../_lib/skill-workspace-channel-options';
import type { SkillWorkspaceChannelRow } from '../_lib/skill-workspace-channel-options';

type EditSkillFormInput = z.input<typeof EditSkillFormSchema>;

interface SkillWorkspaceChannelFieldsProps {
  modality: 'text' | 'voice' | 'both';
  workspaceChannels: SkillWorkspaceChannelRow[];
  register: UseFormRegister<EditSkillFormInput>;
  submitCount: number;
  errors: FieldErrors<EditSkillFormInput>;
}

export function SkillWorkspaceChannelFields({
  modality,
  workspaceChannels,
  register,
  submitCount,
  errors,
}: SkillWorkspaceChannelFieldsProps) {
  const options = skillChannelsForModality(modality, workspaceChannels);

  const channelError = errors.channels;

  if (options.length === 0) {
    return (
      <div className="space-y-2">
        <p className="text-sm text-muted-foreground">
          {modality === 'voice'
            ? 'No IVR channel is configured. Add an ivr channel under Workspace → Channels.'
            : 'No channels are enabled for this workspace. Configure them under Workspace → Channels.'}
        </p>
        {submitCount > 0 && channelError?.message ? (
          <span className="mt-1 block text-xs text-red-600">
            {String(channelError.message)}
          </span>
        ) : null}
      </div>
    );
  }

  return (
    <>
      <div className="flex flex-col gap-2">
        {options.map((ch) => (
          <label key={ch.channel_key} className="flex items-center gap-2">
            <input
              type="checkbox"
              {...register('channels', { required: true })}
              value={ch.channel_key}
            />{' '}
            {ch.display_name}
            <span className="text-muted-foreground font-mono text-xs">
              ({ch.channel_key})
            </span>
          </label>
        ))}
      </div>
      {submitCount > 0 && channelError?.message ? (
        <span className="mt-1 block text-xs text-red-600">
          {String(channelError.message)}
        </span>
      ) : null}
    </>
  );
}
