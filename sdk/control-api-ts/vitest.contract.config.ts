// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { defineConfig } from "vitest/config";

// The contract test runs against a live stack (scripts/sdk-contract.ps1), never in `pnpm test`.
export default defineConfig({
  test: {
    include: ["contract/**/*.test.ts"],
    testTimeout: 60_000,
    hookTimeout: 120_000,
    fileParallelism: false,
  },
});
