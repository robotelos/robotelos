// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { redirect } from 'next/navigation';

import { legacyAgentTabHref } from './_lib/agent-sections';

/**
 * The bare agent address forwards to the first section (Build, Configuration).
 * Old tab links are mapped to the section that holds the tab today,
 * keeping their other query parameters.
 */
export default async function AgentPage(props: {
  params: Promise<{ account: string; id: string }>;
  searchParams: Promise<Record<string, string | string[] | undefined>>;
}) {
  const { account, id } = await props.params;
  const query = await props.searchParams;

  return redirect(legacyAgentTabHref(account, id, query));
}
