// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package faultkit is a toolkit for testing that software survives failures. It
// is generic: it uses only the standard library and knows nothing of Robotelos
// (internal/architecture enforces this), so anyone who builds a store, a
// transport or an agent on Robotelos can use it, and so can unrelated projects.
//
// The pieces:
//
//   - proxy: a TCP proxy that cuts, delays or one-way-drops traffic, and fires a
//     fault when a client sends a chosen statement (a lost COMMIT).
//   - proc: runs the test binary again as a child worker that the test can kill
//     (SIGKILL), freeze (SIGSTOP) and resume (SIGCONT).
//   - wait: Eventually and Consistently, the two waits a fault test needs, with
//     the reason in the failure message.
//   - record: a replayable seed, and evidence (files) that a failed test leaves
//     in its artifact directory.
//
// Stability: experimental until the execution engine's fault tests exist
// (docs/architecture/fault-injection-strategy.md, section 14). Names and
// signatures may still change; nothing outside this module should depend on them
// yet.
package faultkit
