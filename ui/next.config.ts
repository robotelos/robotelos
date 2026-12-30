// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import path from "node:path";
import type { NextConfig } from "next";

// The web app lives in ui/; tracing and Turbopack resolve from the repo root.
const repoRoot = path.resolve(process.cwd(), "..");

const config: NextConfig = {
  // The image (ui/Dockerfile) runs only the traced server: .next/standalone/ui/server.js with the node_modules it needs, and
  // no development packages. The tracing root is the repo root because the UI imports sdk/control-api-ts.
  output: "standalone",
  // No image optimizer, so no sharp and its LGPL-3.0 libvips in the image (ui/pnpm-workspace.yaml ignores sharp);
  // /_next/image is not served.
  images: { unoptimized: true },
  transpilePackages: ["@robotelos/control-api"],
  outputFileTracingRoot: repoRoot,
  turbopack: { root: repoRoot },
};

export default config;
