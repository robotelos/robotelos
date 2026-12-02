import { createInstance } from 'i18next';
import { I18nextProvider } from 'react-i18next';
import { renderToStaticMarkup } from 'react-dom/server';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { I18N_COOKIE_NAME } from '~/lib/i18n/i18n.settings';

import { LanguageSelector } from './language-selector';

const router = vi.hoisted(() => ({ refresh: vi.fn() }));
// What the select was given: there is no browser to open it in, so its own `onValueChange` is called instead of a click.
const select = vi.hoisted(() => ({ value: undefined as string | undefined, choose: (_: string) => {} }));

vi.mock('next/navigation', () => ({ useRouter: () => router }));

vi.mock('~/components/ui/select', () => ({
  Select: (props: { value?: string; onValueChange: (value: string) => void; children: React.ReactNode }) => {
    select.value = props.value;
    select.choose = props.onValueChange;
    return <div>{props.children}</div>;
  },
  SelectTrigger: ({ children }: { children: React.ReactNode }) => <div>{children}</div>,
  SelectValue: () => null,
  SelectContent: ({ children }: { children: React.ReactNode }) => <ul>{children}</ul>,
  SelectItem: ({ value, children }: { value: string; children: React.ReactNode }) => <li data-language={value}>{children}</li>,
}));

async function render(lng: string) {
  const i18n = createInstance();
  await i18n.init({ lng, supportedLngs: ['en', 'de'], fallbackLng: 'en', resources: { en: {}, de: {} } });
  return renderToStaticMarkup(
    <I18nextProvider i18n={i18n}>
      <LanguageSelector />
    </I18nextProvider>,
  );
}

describe('LanguageSelector', () => {
  afterEach(() => {
    vi.unstubAllGlobals();
    router.refresh.mockReset();
  });

  it('offers each language of the application under its own name', async () => {
    const html = await render('en');
    expect(html).toContain('<li data-language="en">English</li>');
    expect(html).toContain('<li data-language="de">Deutsch</li>');
  });

  it('shows the language the page is in', async () => {
    await render('de');
    expect(select.value).toBe('de');
  });

  it('keeps the choice in the cookie the server reads, for the whole site, and asks the server for the page again', async () => {
    const document = { cookie: '' };
    vi.stubGlobal('document', document);
    await render('en');

    select.choose('de');

    const [pair, ...attributes] = document.cookie.split('; ');
    expect(pair).toBe(`${I18N_COOKIE_NAME}=de`);
    expect(attributes).toContain('path=/');
    expect(attributes).toContain('samesite=lax');
    expect(attributes).toContain('max-age=31536000');
    expect(router.refresh).toHaveBeenCalledOnce();
  });

  it('does nothing when the language in use is chosen again', async () => {
    const document = { cookie: '' };
    vi.stubGlobal('document', document);
    await render('de');

    select.choose('de');

    expect(document.cookie).toBe('');
    expect(router.refresh).not.toHaveBeenCalled();
  });
});
