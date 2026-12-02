// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import 'server-only';

import { notFound } from 'next/navigation';

import { toPersonaRow } from '../persona-wire';
import { getApiPersona } from './persona-api';

export async function loadPersona(account: string, id: string) {
  try {
    return toPersonaRow(await getApiPersona(account, id));
  } catch {
    notFound();
  }
}
