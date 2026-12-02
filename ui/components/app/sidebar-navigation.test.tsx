// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { createInstance } from 'i18next';
import { I18nextProvider } from 'react-i18next';
import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it, vi } from 'vitest';

import { SidebarProvider } from '~/components/ui/sidebar';
import { NavigationConfigSchema } from '~/config/navigation-config.schema';

import { SidebarNavigation } from './sidebar-navigation';

const location = vi.hoisted(() => ({ pathname: '/' }));

vi.mock('next/navigation', () => ({ usePathname: () => location.pathname }));
vi.mock('next/link', () => ({
  default: ({ href, children, ...rest }: { href: string; children: React.ReactNode }) => (
    <a href={href} {...rest}>
      {children}
    </a>
  ),
}));

const workspace = {
  label: 'common:routes.workspace',
  hideLabel: true,
  collapsible: false,
  children: [
    { label: 'common:routes.agents', path: '/workspace/acme/agents', description: 'common:navDescriptions.agents', Icon: <svg data-icon="agents" /> },
    { label: 'common:routes.deployments', path: '/workspace/acme/deployments' },
  ],
};

const more = {
  label: 'common:routes.more',
  collapsible: true,
  collapsed: true,
  children: [{ label: 'common:routes.deployments', path: '/workspace/acme/deployments' }],
};

async function render(pathname: string, routes: unknown[] = [workspace], lng = 'en') {
  location.pathname = pathname;
  const i18n = createInstance();
  await i18n.init({
    lng,
    fallbackLng: 'en',
    resources: {
      en: { common: { routes: { workspace: 'Workspace', agents: 'Agents', deployments: 'Deployments', more: 'More' } } },
      de: { common: { routes: { agents: 'Agenten' } } },
    },
  });
  return renderToStaticMarkup(
    <I18nextProvider i18n={i18n}>
      <SidebarProvider>
        <SidebarNavigation config={NavigationConfigSchema.parse({ routes })} />
      </SidebarProvider>
    </I18nextProvider>,
  );
}

/** The opening tag of the entry with this text: the element the browser tests find as `[data-sidebar=menu-button]`. */
function entry(html: string, text: string) {
  const tag = [...html.matchAll(/<a [^>]*data-sidebar="menu-button"[^>]*>(.*?)<\/a>/g)].find((match) => match[1]!.includes(`>${text}<`));
  if (!tag) throw new Error(`no entry "${text}" in ${html}`);
  return tag[0].slice(0, tag[0].indexOf('>') + 1);
}

describe('SidebarNavigation', () => {
  it('marks the entry of the open page as the current one, and no other', async () => {
    const html = await render('/workspace/acme/deployments');
    expect(entry(html, 'Deployments')).toContain('data-active="true"');
    expect(entry(html, 'Deployments')).toContain('aria-current="page"');
    expect(entry(html, 'Agents')).toContain('data-active="false"');
    expect(entry(html, 'Agents')).not.toContain('aria-current');
  });

  it('keeps the entry current on the pages below it', async () => {
    const html = await render('/workspace/acme/deployments/a-support/dev');
    expect(entry(html, 'Deployments')).toContain('data-active="true"');
  });

  it('marks nothing on a page outside the navigation', async () => {
    const html = await render('/workspace/acme/chat');
    expect(html).not.toContain('data-active="true"');
    expect(html).not.toContain('aria-current');
  });

  it('links each entry to its page, with its icon and its translated name', async () => {
    const html = await render('/workspace/acme/chat');
    expect(entry(html, 'Agents')).toContain('href="/workspace/acme/agents"');
    expect(html).toContain('<svg data-icon="agents"></svg><span>Agents</span>');
    expect(entry(await render('/workspace/acme/chat', [workspace], 'de'), 'Agenten')).toContain('href="/workspace/acme/agents"');
  });

  it('names a group by its label even when the label is not drawn', async () => {
    const html = await render('/workspace/acme/agents');
    expect(html).toMatch(/<div[^>]*role="group"[^>]*aria-label="Workspace"/);
    expect(html).not.toContain('data-sidebar="group-label"');
  });

  it('draws the label of a group and names the group by it', async () => {
    const html = await render('/workspace/acme/agents', [{ ...workspace, hideLabel: false }]);
    const id = /<div[^>]*data-sidebar="group-label"[^>]*id="([^"]+)"[^>]*>Workspace<\/div>/.exec(html)?.[1];
    expect(id).toBeTruthy();
    expect(html).toContain(`aria-labelledby="${id}"`);
  });

  it('hides the entries of a group that starts folded and says so on its button', async () => {
    const html = await render('/workspace/acme/agents', [{ ...workspace, children: [workspace.children[0]] }, more]);
    expect(html).toMatch(/<button[^>]*aria-expanded="false"[^>]*>.*?More/);
    expect(html).not.toContain('>Deployments<');
    expect(entry(html, 'Agents')).toContain('data-active="true"');
  });

  it('opens a folded group that holds the current page', async () => {
    const html = await render('/workspace/acme/deployments', [more]);
    expect(html).toMatch(/<button[^>]*aria-expanded="true"/);
    expect(entry(html, 'Deployments')).toContain('data-active="true"');
  });
});
