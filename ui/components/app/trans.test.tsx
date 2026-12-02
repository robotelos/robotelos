import { createInstance } from 'i18next';
import { I18nextProvider } from 'react-i18next';
import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it } from 'vitest';

import { Trans } from './trans';

async function render(node: React.ReactNode, lng = 'en') {
  const i18n = createInstance();
  await i18n.init({
    lng,
    fallbackLng: 'en',
    ns: ['teams'],
    interpolation: { escapeValue: false },
    resources: {
      en: {
        teams: {
          invite: 'Invite members',
          mismatch: 'Signed in as {{currentEmail}}, invited as {{invitedEmail}}',
          bold: 'Removing <strong>{{email}}</strong>',
        },
      },
      de: { teams: { invite: 'Mitglieder einladen' } },
    },
  });
  return renderToStaticMarkup(<I18nextProvider i18n={i18n}>{node}</I18nextProvider>);
}

describe('Trans', () => {
  it('renders the text of the key in the language of the provider', async () => {
    expect(await render(<Trans i18nKey="teams:invite" />)).toBe('Invite members');
    expect(await render(<Trans i18nKey="teams:invite" />, 'de')).toBe('Mitglieder einladen');
  });

  it('puts the values into the text', async () => {
    const html = await render(<Trans i18nKey="teams:mismatch" values={{ currentEmail: 'a@example.test', invitedEmail: 'b@example.test' }} />);
    expect(html).toBe('Signed in as a@example.test, invited as b@example.test');
  });

  it('falls back to the default text when the key has no translation', async () => {
    expect(await render(<Trans i18nKey="teams:unknownKey" defaults="Close" />)).toBe('Close');
  });

  it('escapes a value, so a value cannot inject markup', async () => {
    const html = await render(<Trans i18nKey="teams:mismatch" values={{ currentEmail: '<img src=x>', invitedEmail: 'b' }} />);
    expect(html).toContain('&lt;img src=x&gt;');
    expect(html).not.toContain('<img');
  });

  it('keeps simple emphasis written in the translation', async () => {
    expect(await render(<Trans i18nKey="teams:bold" values={{ email: 'a@example.test' }} />)).toBe('Removing <strong>a@example.test</strong>');
  });
});
