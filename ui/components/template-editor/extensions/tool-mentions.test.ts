// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { describe, expect, it } from "vitest";

import { buildReplacement } from "./tool-mentions";

describe("buildReplacement", () => {
  it("quotes the tool name", () => {
    expect(buildReplacement("search")).toBe("Use the tool 'search'");
  });

  it("escapes a quote in the name", () => {
    expect(buildReplacement("it's")).toBe("Use the tool 'it\\'s'");
  });

  it("escapes a backslash too, so a name ending in one cannot cancel the closing quote", () => {
    expect(buildReplacement("a\\")).toBe("Use the tool 'a\\\\'");
    expect(buildReplacement("a\\'b")).toBe("Use the tool 'a\\\\\\'b'");
  });
});
