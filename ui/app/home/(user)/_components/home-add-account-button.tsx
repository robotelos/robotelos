// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

"use client";

import { useState } from "react";

import { Trans } from "~/components/app/trans";
import { CreateTeamAccountDialog } from "~/components/team-accounts/create-team-account-dialog";
import { Button } from "~/components/ui/button";

/** Button that opens the dialog for creating a team account. */
export function HomeAddAccountButton({ className }: { className?: string }) {
  const [dialogOpen, setDialogOpen] = useState(false);

  return (
    <>
      <Button className={className} onClick={() => setDialogOpen(true)}>
        <Trans i18nKey="account:createTeamButtonLabel" />
      </Button>
      <CreateTeamAccountDialog isOpen={dialogOpen} setIsOpen={setDialogOpen} />
    </>
  );
}
