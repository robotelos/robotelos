// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it } from 'vitest';

import { SecretVersionTable } from './secret-version-table';

const rows = [
  { versionId: 'v-dev', environment: 'dev', state: 'GRANTED' as const },
  { versionId: 'v-prod', environment: 'prod', state: 'PENDING' as const },
];

describe('SecretVersionTable', () => {
  it('shows each version with its environment and its state as the CLI names it', () => {
    const html = renderToStaticMarkup(<SecretVersionTable versions={rows} onRevoke={() => {}} />);
    expect(html).toMatch(/data-environment="dev"[^>]*data-state="GRANTED"/);
    expect(html).toMatch(/data-environment="prod"[^>]*data-state="PENDING"/);
    expect(html).toContain('>GRANTED<');
    expect(html).toContain('>PENDING<');
    expect(html).toContain('v-dev');
  });

  it('offers Revoke only for a granted version, named by its environment', () => {
    const html = renderToStaticMarkup(<SecretVersionTable versions={rows} onRevoke={() => {}} />);
    expect(html.match(/data-test="secret-version-revoke"/g)).toHaveLength(1);
    expect(html).toContain('aria-label="Revoke version v-dev in dev"');
  });
});
