// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import "server-only";

import { notFound } from "next/navigation";

import { ControlApiError } from "~/lib/control-api";
import { secretIdOf } from "~/lib/secrets/secret-versions";

import { type ModelFormData, toFormData } from "../model-wire";
import { getApiModel } from "./model-api";

/**
 * The data of the edit form. The stored credential is write only in the Control API, so the secret fields
 * come back empty and `needsCredential` says whether one is stored at all; saving with those fields empty
 * keeps the stored credential.
 */
export async function loadModelForEdit(accountId: string, id: string): Promise<{
  form: ModelFormData;
  configVersion: number;
  authConfigLoadError: boolean;
  needsCredential: boolean;
  /** The id segment of the credential reference (secret://models/{id}): what the credential versions are read by. */
  secretId?: string;
}> {
  let model;
  try {
    model = await getApiModel(accountId, id);
  } catch (error) {
    // A model that does not exist, or that this user cannot see, is a page that does not exist.
    if (error instanceof ControlApiError && error.status === 404) notFound();
    throw error;
  }
  const { form, configVersion, needsCredential } = toFormData(model);
  return { form, configVersion, authConfigLoadError: false, needsCredential, secretId: secretIdOf(model.secretRef, "secret://models/") };
}
