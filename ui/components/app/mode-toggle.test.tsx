import { createInstance } from 'i18next';
import { I18nextProvider } from 'react-i18next';
import { renderToStaticMarkup } from 'react-dom/server';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import { SubMenuModeToggle } from './mode-toggle';

const theme = vi.hoisted(() => ({ current: 'dark' as string | undefined, setTheme: vi.fn() }));
// What the menu was given: there is no browser to open it in, so the group's own `onValueChange` is called instead of a click.
const group = vi.hoisted(() => ({ value: undefined as string | undefined, choose: (_: string) => {} }));

vi.mock('next-themes', () => ({ useTheme: () => ({ theme: theme.current, setTheme: theme.setTheme }) }));

vi.mock('~/components/ui/dropdown-menu', () => ({
  DropdownMenuSub: ({ children }: { children: React.ReactNode }) => <div data-part="sub">{children}</div>,
  DropdownMenuSubTrigger: ({ children }: { children: React.ReactNode }) => <div data-part="trigger">{children}</div>,
  DropdownMenuSubContent: ({ children }: { children: React.ReactNode }) => <div data-part="content">{children}</div>,
  DropdownMenuRadioGroup: (props: { value?: string; onValueChange: (value: string) => void; children: React.ReactNode }) => {
    group.value = props.value;
    group.choose = props.onValueChange;
    return <div data-part="group">{props.children}</div>;
  },
  DropdownMenuRadioItem: ({ value, children }: { value: string; children: React.ReactNode }) => <div data-option={value}>{children}</div>,
}));

async function render() {
  const i18n = createInstance();
  await i18n.init({
    lng: 'en',
    resources: { en: { common: { theme: 'Theme', lightTheme: 'Light', darkTheme: 'Dark', systemTheme: 'System' } } },
  });
  return renderToStaticMarkup(
    <I18nextProvider i18n={i18n}>
      <SubMenuModeToggle />
    </I18nextProvider>,
  );
}

const text = (html: string) => html.replace(/<svg.*?<\/svg>/g, '').replace(/<[^>]+>/g, '|');

describe('SubMenuModeToggle', () => {
  beforeEach(() => {
    theme.current = 'dark';
    theme.setTheme.mockReset();
  });

  it('offers light, dark and the setting of the system, under "Theme"', async () => {
    const html = await render();
    expect(html.match(/data-part="trigger">(.*?)<div data-part="content"/)?.[1]).toContain('Theme');
    expect([...html.matchAll(/data-option="(\w+)"/g)].map((m) => m[1])).toEqual(['light', 'dark', 'system']);
    expect(text(html)).toContain('Light');
    expect(text(html)).toContain('Dark');
    expect(text(html)).toContain('System');
  });

  it('marks the theme that is in use', async () => {
    await render();
    expect(group.value).toBe('dark');
    theme.current = 'system';
    await render();
    expect(group.value).toBe('system');
  });

  it('switches the theme to the one chosen', async () => {
    await render();
    group.choose('light');
    expect(theme.setTheme).toHaveBeenCalledExactlyOnceWith('light');
  });
});
