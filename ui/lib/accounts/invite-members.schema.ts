// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import * as z from 'zod';

// Validation of the invite dialog: one to five invitations, each an address and a role name, with no
// address repeated (compared without regard to case).
const Address = z.string().email();
const RoleName = z.string().min(1).max(100);

const Invitation = z.object({ role: RoleName, email: Address });

const DUPLICATE_MESSAGE = 'Duplicate emails are not allowed';

type Draft = { invitations: { email: string }[] };

const hasNoRepeatedAddress = ({ invitations }: Draft) => {
  const keys = invitations.map(({ email }) => email.toLowerCase());
  return new Set(keys).size === keys.length;
};

export const InviteMembersSchema = z
  .object({ invitations: z.array(Invitation).min(1).max(5) })
  .refine(hasNoRepeatedAddress, {
    path: ['invitations'],
    message: DUPLICATE_MESSAGE,
  });
