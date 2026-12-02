// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { Playground } from './_components/playground';

// Talk to one of the account's deployed agents over the conversation protocol. Everything is read in the browser: the agents
// through the Control API proxy, the conversation through the protocol proxy, each with its own credential.
export default function PlaygroundPage() {
  return <Playground />;
}
