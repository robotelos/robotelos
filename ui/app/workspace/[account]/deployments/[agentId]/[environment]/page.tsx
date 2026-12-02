// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { RolloutView } from '../../_components/rollout-view';

// One agent in one environment: what runs, what it is doing now, and what a person can do about it.
export default async function RolloutPage(props: { params: Promise<{ agentId: string; environment: string }> }) {
  const { agentId, environment } = await props.params;
  return <RolloutView agentId={agentId} environment={environment} />;
}
