'use client';

import { useState } from 'react';

import { useParams, useRouter } from 'next/navigation';

import { AlertTriangle } from 'lucide-react';
import { useTranslation } from 'react-i18next';

import { Alert, AlertDescription, AlertTitle } from '~/components/ui/alert';
import { PageBody, PageHeader } from '~/components/app/page';
import { toast } from 'sonner';

import { SecretVersions } from '~/components/secrets/secret-versions';
import { PageBackButton } from '~/components/page-back-button';
import { PageBreadcrumbItems } from '~/components/page-breadcrumb-items';
import pathsConfig from '~/config/paths.config';
import { useWorkspacePath } from '~/workspace/[account]/_lib/use-workspace-path';

import { NeedsCredentialAlert } from '../../settings/secrets/_components/needs-credential-alert';
import { updateModelAction } from '../_lib/server/model-actions';
import { ModelForm } from './model-form';
import type { ModelFormData } from './model-form';

export function EditModelPageClient(props: {
  id: string;
  initialModel: ModelFormData;
  /** Active row in `ai_model_versions` (immutable config snapshot). */
  configVersion: number;
  /** True when the stored auth config could not be decrypted from Vault. */
  authConfigLoadError: boolean;
  /** The model's key expires within 30 days or has expired (#1638). */
  /** It takes an API key and has none, e.g. revoked on the Secrets page (#1640). */
  needsCredential: boolean;
  /** The id segment of the credential reference; without one the credential versions are not shown. */
  secretId?: string;
  title: string;
  description: string;
  homeLabel: string;
  modelsLabel: string;
}) {
  const { t } = useTranslation(['models', 'common']);
  const router = useRouter();
  const { account } = useParams<{ account: string }>();
  const [isSubmitting, setIsSubmitting] = useState(false);
  const workspaceModelsPath = useWorkspacePath(pathsConfig.app.workspaceModels);

  const handleSubmit = async (data: ModelFormData, force = false): Promise<void> => {
    setIsSubmitting(true);
    try {
      const { pricingWarning, error, conflict } = await updateModelAction(account, props.id, data, props.configVersion, force);
      if (error) {
        if (conflict) {
          // The model moved on since this page loaded: say so, and let the user save over it knowingly.
          toast.error(error, {
            duration: 15000,
            action: {
              label: t('models:forceSave', { defaultValue: 'Save anyway' }),
              onClick: () => {
                void handleSubmit(data, true);
              },
            },
          });
          return;
        }
        toast.error(error);
        return;
      }
      toast.success(
        t('updateSuccess', { defaultValue: 'Model updated successfully' }),
      );

      if (pricingWarning) {
        toast.warning(pricingWarning, { duration: 12000 });
      }

      router.push(workspaceModelsPath);
    } catch {
      toast.error(t('updateError', { defaultValue: 'Failed to update model' }));
    } finally {
      setIsSubmitting(false);
    }
  };

  return (
    <>
      <PageHeader
        title={props.title}
        description={props.description}
        backButton={<PageBackButton href={pathsConfig.app.workspaceModels} />}
        breadcrumbs={
          <PageBreadcrumbItems
            items={[
              {
                label: props.homeLabel,
                href: pathsConfig.app.workspaceHome,
              },
              {
                label: props.modelsLabel,
                href: pathsConfig.app.workspaceModels,
              },
              { label: props.initialModel.name },
            ]}
          />
        }
      />
      <PageBody>
        <div className="mx-auto max-w-3xl">
          <p
            className="text-muted-foreground mb-4 text-sm"
            data-test="model-config-version"
          >
            {t('models:configSnapshotVersion', {
              defaultValue: 'Config snapshot v{{version}}',
              version: props.configVersion,
            })}
          </p>
          {props.authConfigLoadError ? (
            <Alert
              variant="warning"
              className="mb-4"
              data-test="auth-config-load-error"
            >
              <AlertTriangle className="size-4" />
              <AlertTitle>
                {t('models:authConfigLoadErrorTitle', {
                  defaultValue: 'Stored credentials could not be loaded',
                })}
              </AlertTitle>
              <AlertDescription>
                {t('models:authConfigLoadErrorDescription', {
                  defaultValue:
                    "We couldn't decrypt the stored credentials for this model, so the auth fields below are empty. Please re-enter them and save to restore access — the auth fields shown are not a record of what's currently stored.",
                })}
              </AlertDescription>
            </Alert>
          ) : null}
          {props.needsCredential ? (
            <div className="mb-4">
              <NeedsCredentialAlert kind="model" />
            </div>
          ) : null}
          <ModelForm
            initialData={props.initialModel}
            onSubmit={(data) => handleSubmit(data)}
            isSubmitting={isSubmitting}
          />
          {props.secretId ? <SecretVersions accountId={account} secrets={[{ id: props.secretId }]} /> : null}
        </div>
      </PageBody>
    </>
  );
}
