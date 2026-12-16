import { createI18nServerInstance } from '~/lib/i18n/i18n.server';

import { EditModelPageClient } from '../_components/edit-model-page-client';
import { loadModelForEdit } from '../_lib/server/load-model-for-edit';

async function EditModelPage(props: {
  params: Promise<{ account: string; id: string }>;
}) {
  const i18n = await createI18nServerInstance();
  const { account, id } = await props.params;
  const { form, configVersion, authConfigLoadError, needsCredential, secretId } =
    await loadModelForEdit(account, id);

  return (
    <EditModelPageClient
      id={id}
      initialModel={form}
      configVersion={configVersion}
      authConfigLoadError={authConfigLoadError}
      needsCredential={needsCredential}
      secretId={secretId}
      title={i18n.t('models:editModelTitle', {
        defaultValue: 'Edit AI Model',
      })}
      description={i18n.t('models:editModelDescription', {
        defaultValue:
          'Configure the connection and settings for your AI model.',
      })}
      homeLabel={i18n.t('common:agents', { defaultValue: 'Agents' })}
      modelsLabel={i18n.t('models:pageTitle', { defaultValue: 'Models' })}
    />
  );
}

export default EditModelPage;
