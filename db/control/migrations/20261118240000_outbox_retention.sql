-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- The reconciler removes the outbox events it handled long ago (retention). It may delete only from the
-- outbox; an event it gave up on stays until someone looks at it.
GRANT DELETE ON outbox_events TO robotelos_control;
