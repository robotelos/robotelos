// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// The JSON of the Platform API as the REST gateway writes it: camelCase, and a 64-bit integer as a string.
// Only the fields the Deployments screens read are named here.

export type Int64 = string | number;

export type ApiEnvironment = {
  id: string;
  name: string;
  type: string;
  label: string;
  enabled: boolean;
  promotionRequiresApproval?: boolean;
  promotionRequiresEvaluation?: boolean;
  promotionApproverRoles?: string[];
  promotionMinApprovals?: number;
  progressDeadlineSeconds?: number;
};

export type ApiAgent = { id: string; name: string; description?: string; currentReleaseId?: string };

export type ApiAgentRelease = { id: string; number: number; status: string; digest?: string };

export type ApiFleetObservation = {
  fleetId: string;
  generation: Int64;
  phase: string;
  digest: string;
  message: string;
  candidateDigest: string;
  candidatePercent: number;
};

export type ApiCanaryStep = { percent: number; pause: string; match: string };

export type ApiStrategy = { type: string; steps: ApiCanaryStep[]; match: string; autoPromote: boolean };

export type ApiRolloutConnection = { server: string; bindingVersion: number; scope: string };

export type ApiRollout = {
  agentId: string;
  environment: string;
  generation: Int64;
  // connections are what the generation pins for spec.version: one binding version per MCP server (read-only here).
  spec: { version?: number; strategy?: ApiStrategy | null; paused: boolean; revoked?: boolean; connections?: ApiRolloutConnection[] };
  status: {
    state: string;
    digest: string;
    currentVersion: number;
    previousVersion: number;
    observedGeneration: Int64;
    phase: string;
    message: string;
    observations: ApiFleetObservation[];
    pendingPromotion: string;
    candidateVersion: number;
    currentStep: number;
    paused: boolean;
    split: { percent: number; match: string } | null;
    nextStepAt: string | null;
  };
};

export type ApiDeployment = {
  id: string;
  kind: string;
  status: string;
  version: number;
  digest: string;
  generation: Int64;
  promotionId?: string;
  startTime?: string;
};

export type ApiFleetEvent = {
  id: Int64;
  fleetId: string;
  kind: string;
  agentId: string;
  environment: string;
  generation: Int64;
  phase: string;
  message: string;
  candidatePercent: number;
  createTime: string;
};

export type ApiPromotion = {
  id: string;
  agentId: string;
  version: number;
  fromEnvironment: string;
  toEnvironment: string;
  state: string;
  requestedBy?: string;
  approvals?: number;
  approvalsNeeded?: number;
  failureReason?: string;
};

/**
 * One fleet as ListAccountFleets returns it (api/proto/robotelos/controlplane/v1/platform.proto: Fleet and FleetStatus). The
 * gateway may leave out a field that holds its default value, so every field of the status is optional here.
 */
export type ApiFleetStatus = {
  /** Derived by the control plane: the last sign of life is less than 30 seconds old. There is no disconnect event. */
  connected?: boolean;
  firstSeenTime?: string;
  lastSeenTime?: string;
  agentVersion?: string;
  releasesByPhase?: Record<string, number>;
  pools?: number;
  poolsReady?: number;
  readyReplicas?: number;
};

export type ApiFleet = {
  id: string;
  name: string;
  /** nonprod (serves dev and stg) or prod. */
  fleetClass: string;
  /** The platform's state of the fleet: active or disabled. */
  status?: string;
  observation?: ApiFleetStatus;
};

/** num reads a number that the gateway may have written as a string. */
export function num(value: Int64 | undefined | null): number {
  if (value === undefined || value === null || value === "") return 0;
  const n = typeof value === "number" ? value : Number(value);
  return Number.isFinite(n) ? n : 0;
}
