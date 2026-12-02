// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { PageBody, PageHeader } from "~/components/app/page";

import { withI18n } from "~/lib/i18n/with-i18n";

import { AdminGuard } from "../_components/admin-guard";
import { VoiceCatalogManager } from "./_components/voice-catalog-manager";
import { loadVoiceCatalog } from "./_lib/load-voice-catalog";

export const metadata = { title: "Voice catalog" };

async function VoiceCatalogAdminPage() {
  const catalog = await loadVoiceCatalog();

  return (
    <>
      <PageHeader
        title="Voice catalog"
        description="Platform-wide TTS voices. A workspace can only select voices approved here — voice approval is a platform decision."
      />
      <PageBody>
        <VoiceCatalogManager
          voices={catalog.voices}
          providers={catalog.providers}
          lastSyncedAt={catalog.lastSyncedAt}
          syncEndpoint={catalog.syncEndpoint}
        />
      </PageBody>
    </>
  );
}

export default AdminGuard(withI18n(VoiceCatalogAdminPage));
