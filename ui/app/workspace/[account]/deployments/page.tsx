// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { BoardView } from './_components/board-view';

// What runs where, and whether it works: the board of every agent in every environment. The data is read in the browser
// through the Control API proxy, so that the board can refresh itself while it is open.
export default function DeploymentsPage() {
  return <BoardView />;
}
