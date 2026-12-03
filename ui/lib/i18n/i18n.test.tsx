// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { prerender } from 'react-dom/static';
import { useTranslation } from 'react-i18next';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { createI18nSettings } from './index';
import { I18nProvider } from './provider';
import { initializeServerI18n, parseAcceptLanguageHeader } from './server';

const files: Record<string, Record<string, string>> = {
  'en/common': { hello: 'Hello', onlyEnglish: 'Only in English', greet: 'Hello {{name}}' },
  'de/common': { hello: 'Hallo', greet: 'Hallo {{name}}' },
  'en/teams': { invite: 'Invite members' },
  'de/teams': { invite: 'Mitglieder einladen' },
};

/** Reads the files above, a little later, and remembers what it was asked for. */
function resolverOf(source = files) {
  const asked: string[] = [];
  const resolver = async (language: string, namespace: string) => {
    asked.push(`${language}/${namespace}`);
    await new Promise((resolve) => setTimeout(resolve, 1));
    const file = source[`${language}/${namespace}`];
    if (!file) throw new Error(`no file ${language}/${namespace}`);
    return file;
  };
  return { resolver, asked };
}

const settingsFor = (language: string, namespaces: string[] = ['common', 'teams']) => createI18nSettings({ languages: ['en', 'de'], language, namespaces });

afterEach(() => {
  vi.restoreAllMocks();
});

function withoutComments(html: string): string {
  let previous: string;
  let current = html;
  do {
    previous = current;
    current = current.replace(/<!--[\s\S]*?-->/g, '');
  } while (current !== previous);
  return current;
}

describe('parseAcceptLanguageHeader', () => {
  const accepted = ['en', 'de'];

  it('lists the languages the application has, the most wanted first', () => {
    expect(parseAcceptLanguageHeader('de, en;q=0.8', accepted)).toEqual(['de', 'en']);
    expect(parseAcceptLanguageHeader('en;q=0.5, de;q=0.9', accepted)).toEqual(['de', 'en']);
  });

  it('takes a regional variant for its language', () => {
    expect(parseAcceptLanguageHeader('de-AT,de;q=0.9,en-US;q=0.8,en;q=0.7', accepted)).toEqual(['de', 'en']);
    expect(parseAcceptLanguageHeader('EN-gb', accepted)).toEqual(['en']);
  });

  it('leaves out what the application does not have, and the wildcard', () => {
    expect(parseAcceptLanguageHeader('fr-CH, fr;q=0.9, de;q=0.8, *;q=0.5', accepted)).toEqual(['de']);
    expect(parseAcceptLanguageHeader('fr, it', accepted)).toEqual([]);
  });

  it('keeps the order of the header among equally wanted languages', () => {
    expect(parseAcceptLanguageHeader('en, de', accepted)).toEqual(['en', 'de']);
    expect(parseAcceptLanguageHeader('de, en', accepted)).toEqual(['de', 'en']);
  });

  it('leaves out a language marked as not acceptable', () => {
    expect(parseAcceptLanguageHeader('de;q=0, en;q=0.1', accepted)).toEqual(['en']);
  });

  it('reads a header with spaces and a weight it cannot read as the lowest wish', () => {
    expect(parseAcceptLanguageHeader(' en ; q=0.3 ,de ; q = 0.7 ', accepted)).toEqual(['de', 'en']);
    expect(parseAcceptLanguageHeader('de;q=abc, en;q=0.2', accepted)).toEqual(['en', 'de']);
  });

  it('is empty without a header', () => {
    expect(parseAcceptLanguageHeader(null, accepted)).toEqual([]);
    expect(parseAcceptLanguageHeader(undefined, accepted)).toEqual([]);
    expect(parseAcceptLanguageHeader('', accepted)).toEqual([]);
  });
});

describe('initializeServerI18n', () => {
  it('loads the namespaces of the language and translates with them', async () => {
    const i18n = await initializeServerI18n(settingsFor('de'), resolverOf().resolver);
    expect(i18n.language).toBe('de');
    expect(i18n.t('common:hello')).toBe('Hallo');
    expect(i18n.t('teams:invite')).toBe('Mitglieder einladen');
  });

  it('finds a key without its namespace in any of the namespaces', async () => {
    const i18n = await initializeServerI18n(settingsFor('de'), resolverOf().resolver);
    expect(i18n.t('invite')).toBe('Mitglieder einladen');
  });

  it('falls back to the first language of the application for a text the language lacks', async () => {
    const i18n = await initializeServerI18n(settingsFor('de'), resolverOf().resolver);
    expect(i18n.t('common:onlyEnglish')).toBe('Only in English');
  });

  it('puts a value into the text as it is: React escapes it once, where it is rendered', async () => {
    const i18n = await initializeServerI18n(settingsFor('en'), resolverOf().resolver);
    expect(i18n.t('common:greet', { name: 'R&D <team>' })).toBe('Hello R&D <team>');
  });

  it('asks only for the namespaces it was given', async () => {
    const { resolver, asked } = resolverOf();
    await initializeServerI18n(settingsFor('en', ['teams']), resolver);
    expect(asked).toEqual(['en/teams']);
  });

  it('renders the key of a namespace whose file cannot be read, and the rest as usual', async () => {
    const warn = vi.spyOn(console, 'warn').mockImplementation(() => {});
    const { 'en/teams': _missing, ...withoutTeams } = files;
    const i18n = await initializeServerI18n(settingsFor('en'), resolverOf(withoutTeams).resolver);
    expect(i18n.t('common:hello')).toBe('Hello');
    expect(i18n.t('teams:invite')).toBe('invite');
    expect(warn).toHaveBeenCalledWith(expect.stringContaining('en/teams'), expect.anything());
  });

  it('gives each request its own instance, so two languages at once do not mix', async () => {
    const { resolver } = resolverOf();
    const [german, english] = await Promise.all([initializeServerI18n(settingsFor('de'), resolver), initializeServerI18n(settingsFor('en'), resolver)]);
    expect(german).not.toBe(english);
    expect(german.t('common:hello')).toBe('Hallo');
    expect(english.t('common:hello')).toBe('Hello');
  });
});

describe('I18nProvider', () => {
  function Greeting() {
    const { t, i18n } = useTranslation('common');
    return (
      <p lang={i18n.language}>
        {t('hello')} / {t('teams:invite')}
      </p>
    );
  }

  async function render(language: string, resolver: ReturnType<typeof resolverOf>['resolver'], namespaces?: string[]) {
    const { prelude } = await prerender(
      <I18nProvider settings={settingsFor(language, namespaces)} resolver={resolver}>
        <Greeting />
      </I18nProvider>,
    );
    return withoutComments(await new Response(prelude).text());
  }

  it('renders its children once the translations are there, in the language of the settings', async () => {
    const { resolver } = resolverOf();
    expect(await render('de', resolver)).toContain('<p lang="de">Hallo / Mitglieder einladen</p>');
  });

  it('renders two languages at the same time, each in its own', async () => {
    const { resolver } = resolverOf();
    const [german, english, germanAgain] = await Promise.all([render('de', resolver), render('en', resolver), render('de', resolver)]);
    expect(german).toContain('<p lang="de">Hallo / Mitglieder einladen</p>');
    expect(english).toContain('<p lang="en">Hello / Invite members</p>');
    expect(germanAgain).toBe(german);
  });

  it('loads the files of a language once, however often it renders', async () => {
    const { resolver, asked } = resolverOf();
    // Its own set of namespaces, so no earlier test has loaded it.
    await render('en', resolver, ['teams', 'common']);
    await render('en', resolver, ['teams', 'common']);
    expect([...asked].sort()).toEqual(['en/common', 'en/teams']);
  });
});
