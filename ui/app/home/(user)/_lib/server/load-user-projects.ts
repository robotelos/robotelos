// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import 'server-only';

import { controlApi } from '~/lib/control-api';
import type { ApiAccount } from '~/lib/accounts/accounts-wire';

export type UserProject = ApiAccount;

export async function loadUserProjects({
  page = 1,
  pageSize = 10,
  query = '',
  role = '',
}: {
  page?: number;
  pageSize?: number;
  query?: string;
  role?: string;
}) {
  const list = await controlApi<{ accounts?: ApiAccount[] }>('/api/v1/accounts');
  let data = list.accounts ?? [];

  if (query) {
    const needle = query.toLowerCase();
    data = data.filter((account) => account.name.toLowerCase().includes(needle));
  }

  if (role) {
    data = data.filter((account) => account.accountRole === role);
  }

  data.sort((a, b) => a.name.localeCompare(b.name));
  const total = data.length;
  const start = (page - 1) * pageSize;
  const pageData = data.slice(start, start + pageSize);

  const pageCount = Math.ceil(total / pageSize);

  return {
    data: pageData,
    pageCount,
    total,
  };
}