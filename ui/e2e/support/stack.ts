// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { type APIRequestContext, type Page, expect } from "@playwright/test";
import { execFileSync } from "node:child_process";
import { createHash, randomInt, randomUUID } from "node:crypto";
import { existsSync, readFileSync } from "node:fs";
import { join } from "node:path";

// Helpers for the tests that run against the real stack (scripts/ui-e2e.ps1). They talk to the Control API
// through the Next.js server with the session of the signed-in user, exactly as the pages do, and look into
// the database where the API by design shows nothing (a stored credential).

export interface ApiModel {
  id: string;
  name: string;
  modelType: string;
  provider: string;
  providerModelId: string;
  authStrategy: string;
  authConfig?: Record<string, unknown>;
  labels?: Record<string, string>;
  isActive: boolean;
  contextWindow?: number;
  maxOutputTokens?: number;
  capabilities?: string[];
  hasCredential: boolean;
  version: number;
  /** The id of the current version of the model: what an agent pins. */
  versionId?: string;
  /** The reference to the credential in the secret store (`secret://models/<id>`); the value is never returned. */
  secretRef?: string;
}

export const unique = () => `${Date.now().toString(36)}${randomInt(1000)}`;

/** Runs a query as the database owner, which is not bound by row level security, and returns its output. */
export function sql(query: string): string {
  const container = process.env.ROBOTELOS_E2E_POSTGRES_CONTAINER ?? "robotelos-e2e-postgres-1";
  return execFileSync("docker", ["exec", container, "psql", "-U", "robotelos", "-d", "robotelos", "-tA", "-c", query], { encoding: "utf8" }).trim();
}

export function controlApi(request: APIRequestContext, baseURL: string) {
  // The Next.js proxy refuses a write whose Origin is not the web origin, as the browser would send it.
  const write = { headers: { origin: baseURL, "content-type": "application/json" } };
  const ok = async (response: Awaited<ReturnType<APIRequestContext["get"]>>) => {
    expect(response.ok(), `${response.url()} -> ${response.status()} ${await response.text()}`).toBe(true);
    return response;
  };
  return {
    /** A new team account owned by the user, selected as the active one, so a test works in a clean account. */
    async freshProject(prefix = "e2e"): Promise<string> {
      const created = await ok(await request.post("/api/v1/accounts", { ...write, data: { name: `${prefix} ${unique()}` } }));
      const { id } = (await created.json()) as { id: string };
      await ok(await request.post("/api/v1/users/me/active-account", { ...write, data: { accountId: id } }));
      return id;
    },
    async setActive(accountId: string) {
      await ok(await request.post("/api/v1/users/me/active-account", { ...write, data: { accountId } }));
    },
    async models(accountId: string, includeArchived = false): Promise<ApiModel[]> {
      const response = await ok(await request.get(`/api/v1/accounts/${accountId}/models${includeArchived ? "?includeArchived=true" : ""}`));
      return ((await response.json()) as { models?: ApiModel[] }).models ?? [];
    },
    async model(accountId: string, id: string): Promise<ApiModel> {
      return (await (await ok(await request.get(`/api/v1/accounts/${accountId}/models/${id}`))).json()) as ApiModel;
    },
    /**
     * Creates a model. The spec goes under `spec`; a `credential` among the fields is not part of the spec: a model holds a
     * reference to its credential, and the value is written through the credential intake, as a member would.
     */
    async createModel(accountId: string, fields: Record<string, unknown>): Promise<ApiModel> {
      const { credential, ...spec } = fields;
      const model = (await (await ok(await request.post(`/api/v1/accounts/${accountId}/models`, { ...write, data: { spec } }))).json()) as ApiModel;
      if (typeof credential !== "string" || credential === "") return model;
      const reference = (model.secretRef ?? `secret://models/${model.id}`).replace(/^secret:\/\//, "");
      await ok(await request.put(`/api/v1/accounts/${accountId}/credentials/${reference}`, { headers: { origin: baseURL, "content-type": "text/plain" }, data: credential }));
      return this.model(accountId, model.id);
    },
    /** Archives whatever version the model has (`force`), as a test that only needs an archived model wants it. */
    async archive(accountId: string, id: string) {
      await ok(await request.post(`/api/v1/accounts/${accountId}/models/${id}:archive?force=true`, write));
    },
    /** A model with the fields a test does not care about filled in. */
    async seedModel(accountId: string, name: string, overrides: Record<string, unknown> = {}): Promise<ApiModel> {
      return this.createModel(accountId, {
        name, provider: "openai", providerModelId: "gpt-4.1", authStrategy: "api_key", credential: "sk-seed", ...overrides,
      });
    },
  };
}

/** A form clicked before React has attached to it does nothing; React marks the nodes it hydrated. */
export async function gotoHydrated(page: Page, path: string, selector: string) {
  await page.goto(path);
  await page.waitForFunction((css) => {
    const node = document.querySelector(css);
    return node !== null && Object.keys(node).some((key) => key.startsWith("__reactFiber"));
  }, selector);
}

/**
 * The sealed credential of a reference as the development secret store keeps it (`<dir>/<account>/<sha256 of the
 * reference>.secret`, a JSON object with the key id and the ciphertext), or null when there is none. It is what a
 * test looks at to see that a value was stored sealed, that a rename left it alone and that a new key replaced it.
 */
export function storedCredential(accountId: string, secretRef: string): { keyId: string; ciphertext: string } | null {
  const dir = process.env.ROBOTELOS_WEB_SECRET_STORE_DIR;
  if (!dir) throw new Error("ROBOTELOS_WEB_SECRET_STORE_DIR is not set: run the tests through scripts/ui-e2e.ps1");
  const file = join(dir, accountId, `${createHash("sha256").update(secretRef).digest("hex")}.secret`);
  if (!existsSync(file)) return null;
  const body = JSON.parse(readFileSync(file, "utf8")) as { key_id: string; ciphertext: string };
  return { keyId: body.key_id, ciphertext: body.ciphertext };
}

const sqlText = (value: string) => `'${value.replace(/'/g, "''")}'`;

/**
 * Records that a fleet holds one version of a secret per environment, as an intake grant would (secret_versions). The UI
 * stack has no fleet and no fleet agent, so this creates a fleet too. The control plane needs only the version record:
 * no value and no ciphertext is written anywhere. Returns the version id of each environment.
 */
export function seedSecretVersions(accountId: string, secretRef: string, environments: readonly string[]): Record<string, string> {
  const fleet = `e2e-secrets-${unique()}`;
  sql(`INSERT INTO fleets (name, fleet_class) VALUES (${sqlText(fleet)}, 'nonprod')`);
  const fleetId = sql(`SELECT id FROM fleets WHERE name = ${sqlText(fleet)}`);
  const versions: Record<string, string> = {};
  for (const environment of environments) {
    versions[environment] = randomUUID();
    sql(`INSERT INTO secret_versions (account_id, fleet_id, environment, secret_ref, version_id) VALUES (${sqlText(accountId)}, ${sqlText(fleetId)}, ${sqlText(environment)}, ${sqlText(secretRef)}, ${sqlText(versions[environment])})`);
  }
  return versions;
}

/** The number of revocations recorded for one version of an account. */
export function revocationCount(accountId: string, versionId: string): number {
  return Number(sql(`SELECT count(*) FROM secret_revocations WHERE account_id = ${sqlText(accountId)} AND version_id = ${sqlText(versionId)}`));
}

/** Makes the user with this email a member of the account with the role, as an accepted invitation would. */
export function addMember(accountId: string, email: string, role: string) {
  sql(`INSERT INTO accounts_memberships (user_id, account_id, account_role) SELECT user_id, ${sqlText(accountId)}, ${sqlText(role)} FROM robotelos_users WHERE email = ${sqlText(email)} ON CONFLICT (user_id, account_id) DO UPDATE SET account_role = EXCLUDED.account_role`);
}

/** Ends the membership of the user with this email in the account, so that no later test sees the user as a member. */
export function removeMember(accountId: string, email: string) {
  sql(`DELETE FROM accounts_memberships WHERE account_id = ${sqlText(accountId)} AND user_id = (SELECT user_id FROM robotelos_users WHERE email = ${sqlText(email)})`);
}
