// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { createI18nServerInstance } from "~/lib/i18n/i18n.server";
import { withI18n } from "~/lib/i18n/with-i18n";

import { JoinInvitation } from "./_components/join-invitation";

type JoinSearch = Promise<{ token?: string }>;

export async function generateMetadata() {
  const { t } = await createI18nServerInstance();
  return { title: t("teams:joinTeamAccount") };
}

// The invitation and the session are read in the browser from the Control API, which keeps the session cookie to
// itself. The page only hands the token from the query string on.
async function JoinPage(props: { searchParams: JoinSearch }) {
  const query = await props.searchParams;
  return <JoinInvitation token={query.token ?? ""} />;
}

export default withI18n(JoinPage);
