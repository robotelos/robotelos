// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import 'server-only';

import { controlApi } from '~/lib/control-api';

import { type ApiPlan, groupPlans, toPlanRow } from '../plan-wire';

/** Every version of every plan, grouped by key. */
export async function loadPlans() {
  const response = await controlApi<{ plans?: ApiPlan[] }>('/api/v1/admin/plans');
  return groupPlans((response.plans ?? []).map(toPlanRow));
}
