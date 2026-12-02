// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { createInstance } from 'i18next';
import { renderToStaticMarkup } from 'react-dom/server';
import { I18nextProvider } from 'react-i18next';
import { vi, it, expect, describe } from 'vitest';

import { RoleBadge } from './role-badge';

import { MembershipRoleSelector } from './membership-role-selector';

const choice = vi.hoisted(() => ({ onValueChange: (_: string) => {}, value: '' }));

vi.mock('~/components/ui/select', () => ({
  Select: (p: { value: string; onValueChange: (v: string) => void; children: React.ReactNode }) => {
    choice.onValueChange = p.onValueChange;
    choice.value = p.value;
    return <div data-part="select">{p.children}</div>;
  },
  SelectTrigger: (p: { className?: string; children: React.ReactNode; 'data-test'?: string }) => (
    <button data-test={p['data-test']} className={p.className}>{p.children}</button>
  ),
  SelectValue: () => <i />,
  SelectContent: (p: { children: React.ReactNode }) => <ul>{p.children}</ul>,
  SelectItem: (p: { value: string; disabled?: boolean; children: React.ReactNode; 'data-test'?: string }) => (
    <li data-test={p['data-test']} data-disabled={p.disabled ? 'yes' : 'no'}>{p.children}</li>
  ),
}));

async function render(node: React.ReactNode) {
  const i18n = createInstance();
  await i18n.init({ lng: 'en', resources: { en: { common: { roles: { owner: { label: 'Owner' } } } } } });
  return renderToStaticMarkup(<I18nextProvider i18n={i18n}>{node}</I18nextProvider>);
}

describe('RoleBadge', () => {
  it('shows the translated label of a known role with the default variant', async () => {
    const html = await render(<RoleBadge role="owner" />);
    expect(html).toContain('data-test="member-role-badge"');
    expect(html).toContain('Owner');
  });

  it('falls back to the raw role for a custom role', async () => {
    const html = await render(<RoleBadge role="auditor" />);
    expect(html).toContain('auditor');
  });
});

describe('MembershipRoleSelector', () => {
  it('lists each role, disables the current user role and passes the choice on', async () => {
    const onChange = vi.fn();
    const html = await render(
      <MembershipRoleSelector roles={['owner', 'member']} value="member" currentUserRole="owner" onChange={onChange} triggerClassName="extra" />,
    );
    expect(html).toContain('data-test="role-selector-trigger"');
    expect(html).toMatch(/data-test="role-option-owner" data-disabled="yes"/);
    expect(html).toMatch(/data-test="role-option-member" data-disabled="no"/);
    expect(html).toContain('w-full');
    expect(html).toContain('extra');
    expect(choice.value).toBe('member');
    choice.onValueChange('owner');
    expect(onChange).toHaveBeenCalledWith('owner');
  });
});
