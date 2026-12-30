// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

'use client';

import { useFormContext } from 'react-hook-form';
import { useTranslation } from 'react-i18next';

import { FormMessage } from '~/components/app/form-message';
import { Card } from '~/components/ui/card';
import { FormControl, FormDescription, FormField, FormItem, FormLabel } from '~/components/ui/form';
import { Input } from '~/components/ui/input';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '~/components/ui/select';
import { Textarea } from '~/components/ui/textarea';

import { type NewRows, type PersonaFormValues, fromSelectValue, toSelectValue } from '../_lib/persona-form';
import {
  personaEmotionalStateOptions,
  personaKnowledgeLevelOptions,
  personaLanguageOptions,
  personaToneOptions,
} from '../_lib/schema/write-persona.schema';
import { StringListField } from './string-list-field';

const BEHAVIOR_SUGGESTIONS = ['typos', 'interruptions', 'contradictions'];

function TextField({ name, label, testId }: { name: 'name' | 'tts_voice' | 'spoken_language' | 'speech.style'; label: string; testId: string }) {
  const { control } = useFormContext<PersonaFormValues>();
  return (
    <FormField
      control={control}
      name={name}
      render={({ field }) => (
        <FormItem>
          <FormLabel>{label}</FormLabel>
          <FormControl>
            <Input {...field} value={field.value ?? ''} data-test={testId} />
          </FormControl>
          <FormMessage />
        </FormItem>
      )}
    />
  );
}

/** A number where empty means unset (null). */
function NumberField({ name, label, testId }: { name: 'speech.pause_ms' | 'speech.rate'; label: string; testId: string }) {
  const { control } = useFormContext<PersonaFormValues>();
  return (
    <FormField
      control={control}
      name={name}
      render={({ field }) => (
        <FormItem>
          <FormLabel>{label}</FormLabel>
          <FormControl>
            <Input
              {...field}
              type="number"
              step="any"
              data-test={testId}
              value={field.value ?? ''}
              onChange={(event) => field.onChange(event.target.value === '' ? null : Number(event.target.value))}
            />
          </FormControl>
          <FormMessage />
        </FormItem>
      )}
    />
  );
}

function SelectField({
  name,
  label,
  testId,
  options,
  disabled = false,
  description,
}: {
  name: 'scope' | 'language' | 'tone' | 'knowledge_level' | 'emotional_state';
  label: string;
  testId: string;
  options: { value: string; label: string }[];
  /** A disabled select still holds its value, so the form submits it. */
  disabled?: boolean;
  description?: string;
}) {
  const { control } = useFormContext<PersonaFormValues>();
  return (
    <FormField
      control={control}
      name={name}
      render={({ field }) => (
        <FormItem>
          <FormLabel>{label}</FormLabel>
          <Select disabled={disabled} value={toSelectValue(field.value ?? '')} onValueChange={(value) => field.onChange(fromSelectValue(value))}>
            <FormControl>
              <SelectTrigger data-test={testId}>
                <SelectValue />
              </SelectTrigger>
            </FormControl>
            <SelectContent>
              {options.map((option) => (
                <SelectItem key={option.value} value={toSelectValue(option.value)}>
                  {option.label}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
          {description ? <FormDescription>{description}</FormDescription> : null}
          <FormMessage />
        </FormItem>
      )}
    />
  );
}

/** Every field of PersonaSpec, shared by the create and the edit form. Needs the form context of one of them. The scope is
 * fixed once the persona exists (#676), so the edit form passes scopeLocked: the select shows the stored scope and the
 * form sends it unchanged. */
export function PersonaFields({ newRows, scopeLocked = false }: { newRows: NewRows; scopeLocked?: boolean }) {
  const { t } = useTranslation('personas');
  const { control } = useFormContext<PersonaFormValues>();
  const translated = (values: readonly string[]) => values.map((value) => ({ value, label: t(value.toLowerCase(), { defaultValue: value }) }));
  const optional = (values: readonly string[]) => [{ value: '', label: t('unspecified') }, ...translated(values)];

  return (
    <>
      <Card className="space-y-4 p-6">
        <h3 className="text-lg font-semibold">{t('basicInformation')}</h3>
        <TextField name="name" label={t('personaNameLabel')} testId="persona-name-input" />
        <FormField
          control={control}
          name="description"
          render={({ field }) => (
            <FormItem>
              <FormLabel>{t('descriptionLabel')}</FormLabel>
              <FormControl>
                <Textarea
                  {...field}
                  data-test="persona-description-input"
                  value={field.value ?? ''}
                  placeholder={t('descriptionPlaceholder')}
                  rows={3}
                />
              </FormControl>
              <FormMessage />
            </FormItem>
          )}
        />
        <SelectField
          name="scope"
          label={t('scopeLabel')}
          testId="persona-scope-select"
          disabled={scopeLocked}
          description={scopeLocked ? t('scopeFixed', { defaultValue: 'The scope is set when the persona is created. To move it, delete it and create it again.' }) : undefined}
          options={[
            { value: 'team', label: t('scopeTeam') },
            { value: 'personal', label: t('scopePersonal') },
          ]}
        />
      </Card>

      <Card className="space-y-4 p-6">
        <h3 className="text-lg font-semibold">{t('characteristics')}</h3>
        <div className="grid grid-cols-2 gap-4">
          <SelectField
            name="language"
            label={t('languageLabel')}
            testId="persona-language-select"
            options={personaLanguageOptions.map((value) => ({ value, label: t(`language${value}`, { defaultValue: value }) }))}
          />
          <SelectField name="tone" label={t('toneLabel')} testId="persona-tone-select" options={optional(personaToneOptions)} />
          <SelectField
            name="knowledge_level"
            label={t('knowledgeLevelLabel')}
            testId="persona-knowledge-select"
            options={optional(personaKnowledgeLevelOptions)}
          />
          <SelectField
            name="emotional_state"
            label={t('emotionalStateLabel')}
            testId="persona-emotional-select"
            options={optional(personaEmotionalStateOptions)}
          />
        </div>
        <StringListField newRows={newRows} name="traits" label={t('traitsLabel')} testId="persona-traits" />
        <StringListField
          newRows={newRows}
          name="behavior_modifiers"
          label={t('behaviorModifiersLabel')}
          testId="persona-behavior-modifiers"
          suggestions={BEHAVIOR_SUGGESTIONS.map((value) => ({ value, label: t(value) }))}
        />
      </Card>

      <Card className="space-y-4 p-6">
        <h3 className="text-lg font-semibold">{t('voiceAndSpeech')}</h3>
        <div className="grid grid-cols-2 gap-4">
          <TextField name="tts_voice" label={t('ttsVoiceLabel')} testId="persona-tts-voice-input" />
          <TextField name="spoken_language" label={t('spokenLanguageLabel')} testId="persona-spoken-language-input" />
          <TextField name="speech.style" label={t('speechStyleLabel')} testId="persona-speech-style-input" />
          <NumberField name="speech.pause_ms" label={t('pauseMsLabel')} testId="persona-speech-pause-input" />
          <NumberField name="speech.rate" label={t('rateLabel')} testId="persona-speech-rate-input" />
        </div>
        <StringListField newRows={newRows} name="speech.fillers" label={t('fillersLabel')} testId="persona-fillers" />
        <StringListField newRows={newRows} name="speech.self_corrections" label={t('selfCorrectionsLabel')} testId="persona-self-corrections" />
      </Card>
    </>
  );
}
