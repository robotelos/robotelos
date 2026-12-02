// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

"use client";

import { useTranslation } from "react-i18next";

import { EntityFilters } from "~/components/entity-filters";
import { ACCOUNT_ROLES } from "~/lib/accounts/accounts-wire";

/** Search box and role filter above the project list. */
export function ProjectsFilters() {
  const { t } = useTranslation("teams");

  const options = ACCOUNT_ROLES.map((role) => ({
    value: role,
    label: t("roles." + role, { defaultValue: role }),
  }));

  return (
    <EntityFilters
      searchPlaceholder={t("searchAccounts", { defaultValue: "Search projects..." })}
      filters={[
        {
          paramName: "role",
          options,
          placeholder: t("filterByRole", { defaultValue: "All roles" }),
        },
      ]}
    />
  );
}
