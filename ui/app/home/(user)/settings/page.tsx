// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { PageBody, PageHeader } from "~/components/app/page";
import { PageBreadcrumbItems } from "~/components/page-breadcrumb-items";
import pathsConfig from "~/config/paths.config";
import { PersonalAccountSettingsShell } from "~/features/accounts/personal-account-settings/personal-account-settings-shell";
import { createI18nServerInstance } from "~/lib/i18n/i18n.server";
import { withI18n } from "~/lib/i18n/with-i18n";

import { loadUserWorkspace } from "../_lib/server/load-user-workspace";

export async function generateMetadata() {
  const { t } = await createI18nServerInstance();
  return { title: t("account:settingsTab") };
}

async function ProfileSettingsPage() {
  const [{ t }, { user }] = await Promise.all([createI18nServerInstance(), loadUserWorkspace()]);

  const trail = [
    { label: t("common:routes.home"), href: pathsConfig.app.home },
    { label: t("common:routes.profile") },
  ];

  return (
    <>
      <PageHeader
        displaySidebarTrigger
        title={t("common:routes.profile")}
        description={t("account:accountTabDescription")}
        breadcrumbs={<PageBreadcrumbItems items={trail} />}
      />

      <PageBody>
        <div className="flex w-full flex-1 flex-col lg:max-w-2xl">
          <PersonalAccountSettingsShell userId={user.userId} />
        </div>
      </PageBody>
    </>
  );
}

export default withI18n(ProfileSettingsPage);
