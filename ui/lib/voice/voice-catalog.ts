// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

export interface VoiceCatalogEntry {
  id: string;
  provider: string;
  providerVoiceId: string;
  displayName: string;
  languages: readonly string[];
  labels: Readonly<Record<string, string>>;
  previewUrl: string | null;
  isCurated: boolean;
  isAvailable: boolean;
  syncedAt: string | null;
}

/** Empty language lists are provider-wide; regional tags match their base language. */
export function matchesLanguage(voice: VoiceCatalogEntry, language: string): boolean {
  if (voice.languages.length === 0) return true;
  const base = language.toLocaleLowerCase().split('-')[0];
  return voice.languages.some((tag) => {
    const normalized = tag.toLocaleLowerCase();
    return normalized === language.toLocaleLowerCase() || normalized.split('-')[0] === base;
  });
}
