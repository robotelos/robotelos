// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// The TypeScript domain package (@robotelos/domain) that the pages import, a plain folder aliased in tsconfig.json.
// The Go control plane owns the rest.
export * from "./workspace-scope";
export type { AgentReleaseContextContract, ContextDependency, VariableCatalogEntry } from "./shared/context-contract";
