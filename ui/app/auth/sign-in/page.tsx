// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { ArrowRight } from "lucide-react";

import { Heading } from "~/components/app/heading";
import { Button } from "~/components/ui/button";
import { createI18nServerInstance } from "~/lib/i18n/i18n.server";
import { withI18n } from "~/lib/i18n/with-i18n";
import { getSafeRedirectPath } from "~/lib/safe-redirect-path";

export async function generateMetadata() {
  const { t } = await createI18nServerInstance();
  return { title: t("auth:signIn") };
}

// The only sign-in method is the OIDC login of the configured identity provider, so the page is a heading and one
// button. Passwords, sign-up and password reset belong to the identity provider, and the personal account is created
// on the first sign-in.
async function SignInPage(props: { searchParams: Promise<{ next?: string }> }) {
  const { t } = await createI18nServerInstance();
  const query = await props.searchParams;

  const back = getSafeRedirectPath(query.next, "");
  const loginHref = back ? "/auth/login?next=" + encodeURIComponent(back) : "/auth/login";

  return (
    <>
      <header className="flex flex-col items-center gap-1">
        <Heading level={4} className="tracking-tight">
          {t("auth:signInHeading")}
        </Heading>
        <p className="text-muted-foreground text-center text-sm">
          {t("auth:signInSubheadingIdentityProvider")}
        </p>
      </header>

      <div className="flex w-full flex-col space-y-3">
        <Button
          asChild
          className="flex w-full gap-x-3 text-center"
          data-test="sign-in-identity-provider"
        >
          {/* A plain link on purpose: the login is a control plane route, not a page of this app. */}
          <a href={loginHref}>
            {t("auth:continueWithIdentityProvider")}
            <ArrowRight className="h-4 w-4" aria-hidden="true" />
          </a>
        </Button>
      </div>
    </>
  );
}

export default withI18n(SignInPage);
