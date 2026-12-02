// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

"use client";

import Link from "next/link";
import { useRouter } from "next/navigation";
import { useEffect, useState } from "react";

import { ArrowLeft } from "lucide-react";

import { Heading } from "~/components/app/heading";
import { Loading } from "~/components/app/loading";
import { Trans } from "~/components/app/trans";
import { AcceptInvitationContainer } from "~/components/team-accounts/accept-invitation-container";
import { SignOutInvitationButton } from "~/components/team-accounts/sign-out-invitation-button";
import { Alert, AlertDescription } from "~/components/ui/alert";
import { Button } from "~/components/ui/button";
import {
  AccountsApiError,
  getCurrentUser,
  getInvitation,
  setActiveAccount,
} from "~/lib/accounts/accounts-client";
import { workspaceHomePath, type ApiInvitation } from "~/lib/accounts/accounts-wire";
import { joinOutcome } from "~/lib/accounts/join-outcome";

type JoinState =
  | { kind: "loading" }
  | { kind: "invalid" }
  | { kind: "error" }
  | { kind: "mismatch"; invitation: ApiInvitation; email: string }
  | { kind: "ready"; invitation: ApiInvitation; email: string };

function httpStatus(reason: unknown): number {
  return reason instanceof AccountsApiError ? reason.status : 0;
}

/**
 * Decides what the invitation link shows: not found or expired, signed in with another email than the invited one, or
 * ready to accept. Someone who is not signed in goes to the sign-in and comes back here afterwards.
 */
export function JoinInvitation({ token }: { token: string }) {
  const router = useRouter();
  const [state, setState] = useState<JoinState>({ kind: "loading" });
  const returnTo = "/join?token=" + encodeURIComponent(token);

  useEffect(() => {
    if (!token) {
      setState({ kind: "invalid" });
      return;
    }

    let cancelled = false;

    async function resolve() {
      const [userResult, inviteResult] = await Promise.allSettled([
        getCurrentUser(),
        getInvitation(token),
      ]);
      if (cancelled) return;

      const outcome = joinOutcome({
        invitation:
          inviteResult.status === "fulfilled"
            ? { ok: true, email: inviteResult.value.email }
            : { ok: false, status: httpStatus(inviteResult.reason) },
        user:
          userResult.status === "fulfilled"
            ? { ok: true, email: userResult.value.email }
            : { ok: false, status: httpStatus(userResult.reason) },
      });

      if (outcome.kind === "sign-in") {
        router.replace("/auth/sign-in?next=" + encodeURIComponent(returnTo));
        return;
      }
      if (outcome.kind === "invalid" || outcome.kind === "error") {
        setState({ kind: outcome.kind });
        return;
      }
      if (inviteResult.status !== "fulfilled") return;
      setState({ kind: outcome.kind, invitation: inviteResult.value, email: outcome.email });
    }

    void resolve();

    return () => {
      cancelled = true;
    };
  }, [token, returnTo, router]);

  switch (state.kind) {
    case "loading":
      return <Loading />;

    case "invalid":
      return (
        <div className="flex flex-col space-y-4" data-test="invite-invalid">
          <Heading level={6}>
            <Trans i18nKey="teams:inviteNotFoundOrExpired" />
          </Heading>
          <p className="text-muted-foreground text-sm">
            <Trans i18nKey="teams:inviteNotFoundOrExpiredDescription" />
          </p>
          <Button asChild className="w-full" variant="outline">
            <Link href="/">
              <ArrowLeft className="mr-2 w-4" />
              <Trans i18nKey="teams:backToHome" />
            </Link>
          </Button>
        </div>
      );

    case "error":
      return (
        <Alert variant="destructive" data-test="invite-load-error">
          <AlertDescription>
            <Trans i18nKey="teams:inviteLoadError" />
          </AlertDescription>
        </Alert>
      );

    case "mismatch":
      return (
        <div className="flex flex-col space-y-4" data-test="invite-mismatch">
          <Heading level={6}>
            <Trans i18nKey="teams:inviteAccountMismatch" />
          </Heading>
          <p className="text-muted-foreground text-sm">
            <Trans
              i18nKey="teams:inviteAccountMismatchDescription"
              values={{ currentEmail: state.email, invitedEmail: state.invitation.email }}
            />
          </p>
          <SignOutInvitationButton nextPath={returnTo} />
        </div>
      );

    default:
      return (
        <AcceptInvitationContainer
          email={state.email}
          inviteToken={token}
          accountName={state.invitation.accountName ?? ""}
          signOutNext={returnTo}
          onAccepted={(account) => {
            void setActiveAccount(account.id)
              .catch(() => undefined)
              .finally(() => router.push(workspaceHomePath(account.id)));
          }}
        />
      );
  }
}
