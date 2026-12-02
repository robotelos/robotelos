// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { FleetsView } from '../deployments/_components/fleets-view';

// The fleets that serve the project and whether they are connected. The view sits with the Deployments screens because it
// shares their texts, their German dictionary and their reading of time.
export default function FleetsPage() {
  return <FleetsView />;
}
