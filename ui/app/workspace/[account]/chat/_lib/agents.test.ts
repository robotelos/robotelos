// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { describe, expect, it } from "vitest";

import { configuredAgents } from "./agents";

describe("configuredAgents", () => {
  it("is nothing when there is no setting or it is not a usable list", () => {
    for (const raw of [undefined, "", "{not json", '{"id":"x"}', "[]", '[{"name":"no id"}]', "[1,null]"]) expect(configuredAgents(raw), String(raw)).toBeNull();
  });

  it("takes the agents with an id, naming one after its id when it has no name", () => {
    expect(configuredAgents('[{"id":"mock","name":"Mock agent"},{"id":"echo"},{"name":"skipped"}]')).toEqual([
      { id: "mock", name: "Mock agent", environments: [] },
      { id: "echo", name: "echo", environments: [] },
    ]);
  });
});
