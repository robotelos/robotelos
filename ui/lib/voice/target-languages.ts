/**
 * The languages voice agents are configured for.
 *
 * Keys are **BCP-47 tags**, not bare language codes, and two entries in the
 * target set are not what they look like:
 *
 * - the set is written "CZ", but that is the country — Czech is `cs`
 * - the set is written "ME", but Montenegro is a country and Montenegrin has no
 *   ISO 639-1 code at all (`cnr` in 639-3). `sr-ME` is the nearest tag the
 *   SDK and the providers can act on.
 *
 * The resolver normalises both quirks (`normalizeLanguageKey` in the
 * livekit-agent), so a stored `CZ` still resolves — but offering the correct tag
 * here means nobody has to rely on that.
 */
export interface VoiceTargetLanguage {
  /** BCP-47 tag; the key used in `voiceSettings.languages`. */
  tag: string;
  /** What speakers of the language call it. */
  endonym: string;
  /** English name, for searching. */
  english: string;
}

export const VOICE_TARGET_LANGUAGES: readonly VoiceTargetLanguage[] = [
  { tag: 'de', endonym: 'Deutsch', english: 'German' },
  { tag: 'pl', endonym: 'Polski', english: 'Polish' },
  { tag: 'hu', endonym: 'Magyar', english: 'Hungarian' },
  { tag: 'cs', endonym: 'Čeština', english: 'Czech' },
  { tag: 'sk', endonym: 'Slovenčina', english: 'Slovak' },
  { tag: 'hr', endonym: 'Hrvatski', english: 'Croatian' },
  { tag: 'mk', endonym: 'Македонски', english: 'Macedonian' },
  { tag: 'sq', endonym: 'Shqip', english: 'Albanian' },
  { tag: 'sr', endonym: 'Српски', english: 'Serbian' },
  { tag: 'sr-ME', endonym: 'Crnogorski', english: 'Montenegrin' },
  { tag: 'el', endonym: 'Ελληνικά', english: 'Greek' },
  // Not in the target set, but it is the platform fallback and the language most
  // operators test in, so it has to be selectable.
  { tag: 'en', endonym: 'English', english: 'English' },
] as const;

export function findVoiceTargetLanguage(
  tag: string,
): VoiceTargetLanguage | undefined {
  const needle = tag.trim().toLowerCase();

  return VOICE_TARGET_LANGUAGES.find(
    (language) => language.tag.toLowerCase() === needle,
  );
}

/** `Deutsch (de)` — label for pickers, so the tag being stored stays visible. */
export function formatVoiceTargetLanguage(language: VoiceTargetLanguage) {
  return `${language.endonym} (${language.tag})`;
}
