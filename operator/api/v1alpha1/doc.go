// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package v1alpha1 holds the AgentRuntimePool custom resource: the Kubernetes projection of a
// shared runtime pool whose intent lives in the Robotelos control plane's PostgreSQL. The spec holds
// infrastructure intent only and has one writer (the fleet agent's projector); the status has one
// writer (the operator). It never names an agent, a release or an account.
// +kubebuilder:object:generate=true
// +groupName=runtime.robotelos.io
package v1alpha1
