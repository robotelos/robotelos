// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import "server-only";

import { type Lock, MAX_PAGE_SIZE, collectPages, lockFields, lockQuery } from "~/lib/api-lock";
import { controlApi, putCredential } from "~/lib/control-api";

import type { ApiModel, ApiModelSpec } from "../model-wire";

// The Models service of the Control API (api/proto/robotelos/controlplane/v1/models.proto). Every call names
// the account it works in: the account of the page's URL, never the user's "active" account, which is a
// preference of the user and says nothing about the page that is open.

const modelsPath = (accountId: string, suffix = "") => `/api/v1/accounts/${encodeURIComponent(accountId)}/models${suffix}`;
const one = (accountId: string, id: string, suffix = "") => modelsPath(accountId, `/${encodeURIComponent(id)}${suffix}`);

/** Every model of the account: the pages are read by token, a hundred rows at a time. */
export async function listApiModels(accountId: string, includeArchived: boolean): Promise<ApiModel[]> {
  return collectPages(async (pageToken) => {
    const query = new URLSearchParams({ pageSize: String(MAX_PAGE_SIZE) });
    if (includeArchived) query.set("includeArchived", "true");
    if (pageToken) query.set("pageToken", pageToken);
    const response = await controlApi<{ models?: ApiModel[]; nextPageToken?: string }>(`${modelsPath(accountId)}?${query}`);
    return { items: response.models ?? [], nextPageToken: response.nextPageToken };
  });
}

export async function getApiModel(accountId: string, id: string): Promise<ApiModel> {
  return controlApi<ApiModel>(one(accountId, id));
}

/** The spec carries no credential: the value goes to the credential intake (setApiModelCredential). */
export async function createApiModel(accountId: string, spec: ApiModelSpec): Promise<ApiModel> {
  return controlApi<ApiModel>(modelsPath(accountId), { method: "POST", body: { spec } });
}

export async function updateApiModel(accountId: string, id: string, spec: ApiModelSpec, lock: Lock): Promise<ApiModel> {
  return controlApi<ApiModel>(one(accountId, id), { method: "PUT", body: { spec, ...lockFields(lock) } });
}

export async function setApiModelArchived(accountId: string, id: string, archived: boolean, lock: Lock): Promise<ApiModel> {
  return controlApi<ApiModel>(one(accountId, id, `:${archived ? "archive" : "unarchive"}${lockQuery(lock)}`), { method: "POST" });
}

export async function deleteApiModel(accountId: string, id: string, lock: Lock): Promise<void> {
  await controlApi<void>(one(accountId, id, lockQuery(lock)), { method: "DELETE" });
}

/** Stores or rotates the credential of a model at the reference the model carries. The model does not change. */
export async function setApiModelCredential(accountId: string, model: Pick<ApiModel, "id" | "secretRef">, value: string): Promise<void> {
  await putCredential(accountId, model.secretRef || `secret://models/${model.id}`, value);
}
