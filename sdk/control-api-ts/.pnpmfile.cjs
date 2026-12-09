// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// openapi-typescript builds the schema through the TypeScript compiler API, which TypeScript 7
// (the native compiler this package type checks and builds with) no longer ships. Give the
// generator its own TypeScript 5 instead of the project's TypeScript as a peer.
module.exports = {
  hooks: {
    readPackage(pkg) {
      if (pkg.name === "openapi-typescript") {
        delete pkg.peerDependencies?.typescript;
        pkg.dependencies = { ...pkg.dependencies, typescript: "5.9.3" };
      }
      return pkg;
    },
  },
};
