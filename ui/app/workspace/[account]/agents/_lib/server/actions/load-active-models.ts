// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

"use server";

import { type ModelChoice, loadActiveModelChoices } from "../load-selector-data";

/** The models the model picker offers, for the account of the page that asks. */
export async function loadActiveModelsAction(account: string): Promise<ModelChoice[]> {
  return loadActiveModelChoices(account);
}
