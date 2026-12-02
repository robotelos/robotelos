// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { EntityListPage } from "~/components/entity-list-page";
import { createI18nServerInstance } from "~/lib/i18n/i18n.server";
import { withI18n } from "~/lib/i18n/with-i18n";

import { HomeAddAccountButton } from "./_components/home-add-account-button";
import { ProjectsFilters } from "./_components/projects-filters";
import { ProjectsTable } from "./_components/projects-table";
import { loadUserProjects } from "./_lib/server/load-user-projects";

const PAGE_SIZE = 10;

type HomeSearch = { page?: string; query?: string; role?: string };

export async function generateMetadata() {
  const { t } = await createI18nServerInstance();
  return { title: t("account:homePage") };
}

async function ProjectsHomePage({ searchParams }: { searchParams: Promise<HomeSearch> }) {
  const [{ t }, search] = await Promise.all([createI18nServerInstance(), searchParams]);

  const page = Number.parseInt(search?.page ?? "1", 10);
  const query = search?.query ?? "";
  const role = search?.role ?? "";

  const { data, pageCount } = await loadUserProjects({ page, pageSize: PAGE_SIZE, query, role });

  return (
    <EntityListPage
      title={t("account:projectsPageTitle")}
      description={t("account:projectsPageDescription")}
      breadcrumbs={[{ label: t("account:projectsPageTitle") }]}
      displaySidebarTrigger
      filters={<ProjectsFilters />}
      toolbar={<HomeAddAccountButton />}
    >
      <ProjectsTable data={data} page={page} pageSize={PAGE_SIZE} pageCount={pageCount} />
    </EntityListPage>
  );
}

export default withI18n(ProjectsHomePage);
