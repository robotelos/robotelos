// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { describe, expect, it, vi } from "vitest";

vi.mock("server-only", () => ({}));

import { ControlApiError } from "~/lib/control-api";

import { fixtureActionResult } from "./fixture-action-result";

describe("fixtureActionResult", () => {
  it("returns API refusals as serializable results", async () => {
    const result = await fixtureActionResult(async () => {
      throw new ControlApiError(409, "The fixture version has changed.");
    });

    expect(result).toEqual({ success: false, error: "The fixture version has changed." });
  });

  it("returns successful action data", async () => {
    const result = await fixtureActionResult(async () => ({ id: "fixture-1" }));

    expect(result).toEqual({ success: true, data: { id: "fixture-1" } });
  });

  it("rethrows unexpected failures", async () => {
    const failure = new Error("unexpected");

    await expect(fixtureActionResult(async () => { throw failure; })).rejects.toBe(failure);
  });
});
