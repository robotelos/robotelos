// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import 'server-only';

import { toPersonaRow, type PersonaRow } from '../persona-wire';
import { listApiPersonas } from './persona-api';

export async function loadPersonas(account: string, params: {
  page: number;
  pageSize: number;
  query?: string;
  tone?: string;
  knowledgeLevel?: string;
  emotionalState?: string;
  behaviorModifier?: string;
  scope?: string;
  orderBy?: string;
}) {
  const response = await listApiPersonas(account, params);
  return {
    data: (response.personas ?? []).map(toPersonaRow),
    total: response.total ?? response.totalSize ?? 0,
    page: response.page ?? 1,
    pageSize: params.pageSize,
    pageCount: response.pageCount ?? 1,
  } satisfies { data: PersonaRow[]; total: number; page: number; pageSize: number; pageCount: number };
}
