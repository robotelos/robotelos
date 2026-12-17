// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

'use server';

import { revalidatePath } from 'next/cache';

import { ControlApiError, controlApi } from '~/lib/control-api';

import { type ApiPlan, type PlanForm, type PlanRow, toPlanRow, validatePlanForm } from './_lib/plan-wire';

// The Control API refuses what a caller may not do, and says why; an expected refusal comes back as data, because
// Next.js redacts an error thrown across a server action boundary.
async function answer(work: () => Promise<PlanRow>): Promise<{ success: true; plan: PlanRow } | { success: false; error: string }> {
  try {
    const plan = await work();
    revalidatePath('/admin/plans');
    return { success: true, plan };
  } catch (error) {
    if (error instanceof ControlApiError) return { success: false, error: error.message };
    throw error;
  }
}

function body(form: PlanForm) {
  return {
    key: form.key,
    name: form.name.trim(),
    description: form.description.trim(),
    currency: form.currency,
    baseFee: form.baseFee,
    includedCredits: form.includedCredits.trim(),
    creditPrice: form.creditPrice,
  };
}

export async function createPlanAction(form: PlanForm) {
  return answer(async () => {
    if (Object.keys(validatePlanForm(form)).length > 0) throw new ControlApiError(400, 'The plan is not valid.');
    return toPlanRow(await controlApi<ApiPlan>('/api/v1/admin/plans', { method: 'POST', body: { plan: body(form) } }));
  });
}

/** basedOnVersion is the version of the draft that was read; a moved version is refused, not overwritten. */
export async function updatePlanAction(form: PlanForm, basedOnVersion: number) {
  return answer(async () => {
    if (Object.keys(validatePlanForm(form)).length > 0) throw new ControlApiError(400, 'The plan is not valid.');
    return toPlanRow(
      await controlApi<ApiPlan>(`/api/v1/admin/plans/${encodeURIComponent(form.key)}`, {
        method: 'PUT',
        body: { plan: body(form), basedOnVersion },
      }),
    );
  });
}

export async function publishPlanAction(key: string, version: number) {
  return answer(async () => toPlanRow(await controlApi<ApiPlan>(`/api/v1/admin/plans/${encodeURIComponent(key)}/publish`, { method: 'POST', body: { version } })));
}

export async function archivePlanAction(key: string, version: number) {
  return answer(async () => toPlanRow(await controlApi<ApiPlan>(`/api/v1/admin/plans/${encodeURIComponent(key)}/archive`, { method: 'POST', body: { version } })));
}

export async function createPlanVersionAction(key: string) {
  return answer(async () => toPlanRow(await controlApi<ApiPlan>(`/api/v1/admin/plans/${encodeURIComponent(key)}/versions`, { method: 'POST', body: {} })));
}
