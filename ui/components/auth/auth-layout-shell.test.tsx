// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it } from 'vitest';

import { AuthLayoutShell } from './auth-layout-shell';

const Logo = () => <img alt="Robotelos" data-test="logo" />;

describe('AuthLayoutShell', () => {
  it('puts the page into the one main landmark, with the logo above it', () => {
    const html = renderToStaticMarkup(
      <AuthLayoutShell Logo={Logo}>
        <h1>Sign in</h1>
      </AuthLayoutShell>,
    );
    expect(html.match(/<main/g)).toHaveLength(1);
    expect(html).toMatch(/<main[^>]*>(?:(?!<\/main>).)*<h1>Sign in<\/h1>/);
    expect(html.indexOf('data-test="logo"')).toBeGreaterThan(-1);
    expect(html.indexOf('data-test="logo"')).toBeLessThan(html.indexOf('<main'));
  });

  it('draws no logo when it is given none', () => {
    const html = renderToStaticMarkup(
      <AuthLayoutShell>
        <h1>Join</h1>
      </AuthLayoutShell>,
    );
    expect(html).not.toContain('data-test="logo"');
    expect(html).toContain('<h1>Join</h1>');
  });
});
