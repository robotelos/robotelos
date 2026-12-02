import { EntityListPage } from '~/components/entity-list-page';
import {
  createWorkspaceAccountPath,
  default as pathsConfig,
} from '~/config/paths.config';
import { createI18nServerInstance } from '~/lib/i18n/i18n.server';

import { ChannelsPageToolbar } from './_components/channels-page-toolbar';
import { ChannelsTable } from './_components/channels-table';
import { toChannelRow } from './_lib/channel-wire';
import { listAllApiChannels } from './_lib/server/channel-api';

async function ChannelsPage(props: { params: Promise<{ account: string }> }) {
  const i18n = await createI18nServerInstance();
  const { account } = await props.params;
  const channels = (await listAllApiChannels(account)).map(toChannelRow);

  return (
    <EntityListPage
      title={i18n.t('channels:pageTitle')}
      description={i18n.t('channels:pageDescription')}
      breadcrumbs={[
        {
          label: i18n.t('common:routes.workspace'),
          href: createWorkspaceAccountPath(
            pathsConfig.app.workspaceHome,
            account,
          ),
        },
        { label: i18n.t('channels:pageTitle') },
      ]}
      toolbar={<ChannelsPageToolbar canCreate />}
    >
      {/* The Control API refuses a change the caller may not make; the page shows its refusal. */}
      <ChannelsTable data={channels} canUpdate canDelete />
    </EntityListPage>
  );
}

export default ChannelsPage;
