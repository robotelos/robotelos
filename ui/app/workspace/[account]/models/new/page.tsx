'use client';

import { useState } from 'react';

import Link from 'next/link';
import { useParams, useRouter } from 'next/navigation';

import { ArrowLeft } from 'lucide-react';
import { useTranslation } from 'react-i18next';

import { Button } from '~/components/ui/button';
import { PageBody, PageHeader } from '~/components/app/page';
import { toast } from 'sonner';

import { PageBreadcrumbItems } from '~/components/page-breadcrumb-items';
import pathsConfig from '~/config/paths.config';
import { useWorkspacePath } from '~/workspace/[account]/_lib/use-workspace-path';

import { ModelForm } from '../_components/model-form';
import type { WriteAiModel } from '../_lib/schema/ai-model.schema';
import { addModelAction } from '../_lib/server/model-actions';

function NewModelPage() {
  const { t } = useTranslation('models');
  const router = useRouter();
  const { account } = useParams<{ account: string }>();
  const [isSubmitting, setIsSubmitting] = useState(false);
  const workspaceModelsPath = useWorkspacePath(pathsConfig.app.workspaceModels);

  const handleSubmit = async (data: WriteAiModel) => {
    setIsSubmitting(true);
    try {
      const { pricingWarning, error } = await addModelAction(account, data);
      // The API said why it refused the model: show that, not a generic failure.
      if (error) {
        toast.error(error);
        return;
      }
      toast.success(
        t('createSuccess', { defaultValue: 'Model added successfully' }),
      );

      // Saving succeeded, but the model is not fully usable until the platform
      // can price it — say so now rather than at the first blocked call.
      if (pricingWarning) {
        toast.warning(pricingWarning, { duration: 12000 });
      }

      router.push(workspaceModelsPath);
    } catch {
      toast.error(t('createError', { defaultValue: 'Failed to add model' }));
    } finally {
      setIsSubmitting(false);
    }
  };

  return (
    <>
      <PageHeader
        title={t('addModelTitle', { defaultValue: 'Add New AI Model' })}
        description={t('modelDescription', {
          defaultValue:
            'Configure the connection and authentication for your LLM models.',
        })}
        backButton={
          <Link href={workspaceModelsPath}>
            <Button variant="ghost" size="sm" className="gap-2">
              <ArrowLeft className="size-4" />
              <span>{t('backToModels')}</span>
            </Button>
          </Link>
        }
        breadcrumbs={
          <PageBreadcrumbItems
            items={[
              {
                label: t('common:routes.home'),
                href: pathsConfig.app.workspaceHome,
              },
              {
                label: t('models:pageTitle'),
                href: pathsConfig.app.workspaceModels,
              },
              { label: t('models:addModelTitle') },
            ]}
          />
        }
      />
      <PageBody>
        <div className="mx-auto max-w-3xl">
          <ModelForm onSubmit={handleSubmit} isSubmitting={isSubmitting} />
        </div>
      </PageBody>
    </>
  );
}

export default NewModelPage;
