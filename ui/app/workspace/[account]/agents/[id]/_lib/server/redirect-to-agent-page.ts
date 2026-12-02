// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import 'server-only';

import { redirect } from 'next/navigation';

import { agentSectionHref, type AgentSectionPage } from '../agent-sections';

type SearchParams = Record<string, string | string[] | undefined>;

interface LegacyPageProps {
  params: Promise<Record<string, string>>;
  searchParams: Promise<SearchParams>;
}

/**
 * Old agent sub-pages (compare, publish, tests) now live in agent sections.
 * Send the visitor to the section address and keep the query string.
 */
export async function redirectToAgentPage(
  props: LegacyPageProps,
  page: AgentSectionPage,
  subPath: (params: Record<string, string>) => string = () => '',
): Promise<never> {
  const resolved = await Promise.all([props.params, props.searchParams]);
  const [params, search] = resolved;

  const target = agentSectionHref(params.account ?? '', params.id ?? '', page, search);
  const separator = target.indexOf('?');
  const base = separator < 0 ? target : target.slice(0, separator);
  const query = separator < 0 ? '' : target.slice(separator + 1);

  return redirect(base + subPath(params) + (query === '' ? '' : '?' + query));
}
