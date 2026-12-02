'use client';

import { useMemo, useState } from 'react';

import type { VoiceCatalogEntry } from '~/lib/voice/voice-catalog';
import { matchesLanguage } from '~/lib/voice/voice-catalog';
import { ChevronDown, Plus, Trash2 } from 'lucide-react';
import { useTranslation } from 'react-i18next';

import { Badge } from '~/components/ui/badge';
import { Button } from '~/components/ui/button';
import { Input } from '~/components/ui/input';
import { Label } from '~/components/ui/label';
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '~/components/ui/select';

import {
  VOICE_TARGET_LANGUAGES,
  findVoiceTargetLanguage,
} from '~/lib/voice/target-languages';

export interface VoiceLanguageProfile {
  ttsVoice?: string;
  ttsModel?: string;
  sttModel?: string;
  sttLanguage?: string;
}

export interface PlatformVoiceDefaults {
  sttModel: string;
  ttsModel: string;
  ttsVoice: string;
}

export type VoiceLanguageMap = Record<string, VoiceLanguageProfile>;

const PLATFORM_DEFAULT = '__default__';

function languageLabel(tag: string) {
  const known = findVoiceTargetLanguage(tag);

  return known ? `${known.endonym} (${known.tag})` : tag;
}

/**
 * Per-language voice configuration for one agent release.
 *
 * Its own component rather than more inline JSX in `agent-form.tsx`, which is
 * already ~1,800 lines.
 *
 * Two UX rules are load-bearing:
 *
 *  * **No rows is not an error.** An agent with an empty map behaves exactly as
 *    it did before this feature — one platform-default voice for every language
 *    — so the empty state says that rather than showing a bare table.
 *  * **Model strings are hidden behind "Advanced".** The audience is a NatCo
 *    product owner picking a voice, not an engineer picking a model, and
 *    exposing model strings invites the voice/model provider mismatch that
 *    save-time validation exists to catch.
 */
export function VoiceLanguageTable(props: {
  value: VoiceLanguageMap;
  defaultLanguage?: string;
  selectableVoices: readonly VoiceCatalogEntry[];
  /**
   * What a language with no row of its own actually gets.
   *
   * Displayed rather than summarised as the words "platform default": three
   * fields all reading "platform default" hid, among other things, that the
   * fallback voice is not verified for German.
   */
  platformDefaults: PlatformVoiceDefaults;
  disabled?: boolean;
  onChange: (next: VoiceLanguageMap) => void;
  onDefaultLanguageChange: (next: string | undefined) => void;
}) {
  const { t } = useTranslation('agent');
  const [pendingTag, setPendingTag] = useState('');

  // The catalog entry behind the default voice id, when it is one this
  // workspace can see. Absent is normal rather than broken — the default may
  // not be curated — and then the id itself is shown, which is still more than
  // the words "platform default".
  const defaultVoiceEntry = useMemo(
    () =>
      props.selectableVoices.find(
        (voice) => voice.providerVoiceId === props.platformDefaults.ttsVoice,
      ),
    [props.selectableVoices, props.platformDefaults.ttsVoice],
  );

  const defaultVoiceLabel =
    defaultVoiceEntry?.displayName ?? props.platformDefaults.ttsVoice;
  const [expanded, setExpanded] = useState<Set<string>>(new Set());

  const rows = useMemo(
    () => Object.entries(props.value).sort(([a], [b]) => a.localeCompare(b)),
    [props.value],
  );

  const available = VOICE_TARGET_LANGUAGES.filter(
    (language) => !(language.tag in props.value),
  );

  function patch(tag: string, patchValue: Partial<VoiceLanguageProfile>) {
    props.onChange({
      ...props.value,
      [tag]: { ...props.value[tag], ...patchValue },
    });
  }

  function remove(tag: string) {
    const next = { ...props.value };
    delete next[tag];
    props.onChange(next);

    if (props.defaultLanguage === tag) {
      // A default pointing at a deleted row would silently resolve to nothing.
      props.onDefaultLanguageChange(undefined);
    }
  }

  function add() {
    const tag = pendingTag.trim();

    if (!tag || tag in props.value) return;

    props.onChange({ ...props.value, [tag]: {} });
    setPendingTag('');
  }

  return (
    <div className="space-y-4">
      {rows.length === 0 ? (
        <div className="text-muted-foreground space-y-1 rounded-md border border-dashed p-4 text-sm">
          <p>{t('voiceLanguagesEmpty')}</p>
          <p className="text-xs">
            {t('voiceLanguagesEmptyResolved', {
              voice: defaultVoiceLabel,
              ttsModel: props.platformDefaults.ttsModel,
              sttModel: props.platformDefaults.sttModel,
            })}
          </p>
        </div>
      ) : (
        <div className="space-y-3">
          {rows.map(([tag, profile]) => {
            const voices = props.selectableVoices.filter((voice) =>
              matchesLanguage(voice, tag),
            );
            const isExpanded = expanded.has(tag);
            const selectedMissing =
              !!profile.ttsVoice &&
              !voices.some(
                (voice) => voice.providerVoiceId === profile.ttsVoice,
              );

            return (
              <div key={tag} className="space-y-3 rounded-md border p-3">
                <div className="flex flex-wrap items-end gap-3">
                  <div className="min-w-[140px]">
                    <Label className="text-xs">
                      {t('voiceLanguageColumn')}
                    </Label>
                    <div className="pt-1 text-sm font-medium">
                      {languageLabel(tag)}
                    </div>
                  </div>

                  <div className="min-w-[220px] flex-1">
                    <Label className="text-xs">{t('voiceColumn')}</Label>
                    {voices.length === 0 ? (
                      <div className="text-muted-foreground pt-2 text-sm">
                        {t('voiceNoApproved', {
                          language: languageLabel(tag),
                        })}
                      </div>
                    ) : (
                      <Select
                        value={profile.ttsVoice ?? ''}
                        disabled={props.disabled}
                        onValueChange={(value) =>
                          patch(tag, { ttsVoice: value })
                        }
                      >
                        <SelectTrigger
                          aria-label={`${t('voiceColumn')} ${tag}`}
                        >
                          <SelectValue
                            placeholder={t('voicePlatformDefaultNamed', {
                              value: defaultVoiceLabel,
                            })}
                          />
                        </SelectTrigger>
                        <SelectContent>
                          {voices.map((voice) => (
                            <SelectItem
                              key={voice.id}
                              value={voice.providerVoiceId}
                            >
                              {voice.displayName}
                            </SelectItem>
                          ))}
                        </SelectContent>
                      </Select>
                    )}
                  </div>

                  <Button
                    type="button"
                    variant="ghost"
                    size="sm"
                    disabled={props.disabled}
                    onClick={() =>
                      setExpanded((current) => {
                        const copy = new Set(current);
                        if (copy.has(tag)) copy.delete(tag);
                        else copy.add(tag);
                        return copy;
                      })
                    }
                  >
                    <ChevronDown
                      className={`mr-1 size-4 ${isExpanded ? 'rotate-180' : ''}`}
                    />
                    {t('voiceAdvanced')}
                  </Button>

                  <Button
                    type="button"
                    variant="ghost"
                    size="icon"
                    aria-label={t('voiceRemoveLanguage', { language: tag })}
                    disabled={props.disabled}
                    onClick={() => remove(tag)}
                  >
                    <Trash2 className="size-4" />
                  </Button>
                </div>

                {!profile.ttsVoice &&
                defaultVoiceEntry &&
                !matchesLanguage(defaultVoiceEntry, tag) ? (
                  // This row exists but pins no voice, so it falls through to
                  // the platform default — which the catalog says is not
                  // offered for this language. Worth saying out loud: it is
                  // invisible otherwise, and the symptom is an accent nobody
                  // chose.
                  <Badge variant="outline">
                    {t('voiceDefaultLacksLanguage', {
                      voice: defaultVoiceLabel,
                      language: languageLabel(tag),
                    })}
                  </Badge>
                ) : null}

                {selectedMissing ? (
                  // The configured voice is no longer approved or was withdrawn
                  // at the provider. Silence here would mean discovering it when
                  // a call fails.
                  <Badge variant="outline">
                    {t('voiceUnavailable', { voice: profile.ttsVoice })}
                  </Badge>
                ) : null}

                {isExpanded ? (
                  <div className="grid gap-3 sm:grid-cols-3">
                    <div>
                      <Label className="text-xs">{t('voiceTtsModel')}</Label>
                      <Input
                        placeholder={t('voicePlatformDefaultNamed', {
                          value: props.platformDefaults.ttsModel,
                        })}
                        value={profile.ttsModel ?? ''}
                        disabled={props.disabled}
                        onChange={(event) =>
                          patch(tag, {
                            ttsModel: event.target.value || undefined,
                          })
                        }
                      />
                    </div>
                    <div>
                      <Label className="text-xs">{t('voiceSttModel')}</Label>
                      <Input
                        placeholder={t('voicePlatformDefaultNamed', {
                          value: props.platformDefaults.sttModel,
                        })}
                        value={profile.sttModel ?? ''}
                        disabled={props.disabled}
                        onChange={(event) =>
                          patch(tag, {
                            sttModel: event.target.value || undefined,
                          })
                        }
                      />
                    </div>
                    <div>
                      <Label className="text-xs">{t('voiceSttLanguage')}</Label>
                      <Input
                        placeholder={tag}
                        value={profile.sttLanguage ?? ''}
                        disabled={props.disabled}
                        onChange={(event) =>
                          patch(tag, {
                            sttLanguage: event.target.value || undefined,
                          })
                        }
                      />
                    </div>
                  </div>
                ) : null}
              </div>
            );
          })}
        </div>
      )}

      <div className="flex flex-wrap items-end gap-3">
        <div className="min-w-[220px]">
          <Label className="text-xs">{t('voiceAddLanguage')}</Label>
          <Select
            value={pendingTag}
            disabled={props.disabled || available.length === 0}
            onValueChange={setPendingTag}
          >
            <SelectTrigger aria-label={t('voiceAddLanguage')}>
              <SelectValue placeholder={t('voiceChooseLanguage')} />
            </SelectTrigger>
            <SelectContent>
              {available.map((language) => (
                <SelectItem key={language.tag} value={language.tag}>
                  {language.endonym} ({language.tag})
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>

        <Button
          type="button"
          variant="outline"
          disabled={props.disabled || !pendingTag}
          onClick={add}
        >
          <Plus className="mr-2 size-4" />
          {t('voiceAdd')}
        </Button>

        {rows.length > 0 ? (
          <div className="min-w-[220px]">
            <Label className="text-xs">{t('voiceFallbackLanguage')}</Label>
            <Select
              value={props.defaultLanguage ?? PLATFORM_DEFAULT}
              disabled={props.disabled}
              onValueChange={(value) =>
                props.onDefaultLanguageChange(
                  value === PLATFORM_DEFAULT ? undefined : value,
                )
              }
            >
              <SelectTrigger aria-label={t('voiceFallbackLanguage')}>
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value={PLATFORM_DEFAULT}>
                  {t('voicePlatformDefaultVoice')}
                </SelectItem>
                {rows.map(([tag]) => (
                  <SelectItem key={tag} value={tag}>
                    {languageLabel(tag)}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
        ) : null}
      </div>
    </div>
  );
}
