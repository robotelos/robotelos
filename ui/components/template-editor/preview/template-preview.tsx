// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

'use client';

import { useEffect, useState } from 'react';

import { AlertCircle, Check, Copy } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import ReactMarkdown from 'react-markdown';
import remarkGfm from 'remark-gfm';

import { Button } from '~/components/ui/button';
import { Card, CardContent, CardHeader, CardTitle } from '~/components/ui/card';

import { compileHandlebars } from '../utils/compile-handlebars';

type TemplatePreviewProps = {
  template: string;
  mockData: Record<string, unknown>;
};

/** Wait this long after the last edit before the template is compiled again. */
const COMPILE_DELAY_MS = 300;
/** Time the copy button shows its confirmation. */
const COPIED_FLASH_MS = 2000;

/** Renders a handlebars template with sample data as markdown, with a copy button. */
export function TemplatePreview({ template, mockData }: TemplatePreviewProps) {
  const { t } = useTranslation('common');

  const [rendered, setRendered] = useState<string | null>(null);
  const [problem, setProblem] = useState<string | null>(null);
  const [wasCopied, setWasCopied] = useState(false);

  // Debounced: typing in the editor must not compile on every key.
  useEffect(() => {
    const handle = setTimeout(() => {
      const compiled = compileHandlebars(template, mockData);
      setRendered(compiled.output);
      setProblem(compiled.error);
    }, COMPILE_DELAY_MS);

    return () => clearTimeout(handle);
  }, [template, mockData]);

  const copyOutput = async () => {
    if (!rendered) return;

    await navigator.clipboard.writeText(rendered);
    setWasCopied(true);
    setTimeout(() => setWasCopied(false), COPIED_FLASH_MS);
  };

  const CopyIcon = wasCopied ? Check : Copy;

  return (
    <Card>
      <CardHeader className="flex flex-row items-center justify-between">
        <CardTitle className="text-sm font-medium">{t('templateEditor.tabs.preview')}</CardTitle>

        {rendered && (
          <Button type="button" variant="ghost" size="sm" disabled={wasCopied} onClick={copyOutput}>
            <CopyIcon className="mr-2 h-4 w-4" />
            {wasCopied ? t('templateEditor.copied') : t('templateEditor.copyToClipboard')}
          </Button>
        )}
      </CardHeader>

      <CardContent>
        {problem ? (
          <div className="bg-destructive/10 text-destructive flex items-start gap-2 rounded-md p-4">
            <AlertCircle className="mt-0.5 h-5 w-5 flex-shrink-0" />
            <div>
              <p className="font-medium">{t('templateEditor.previewError')}</p>
              <p className="mt-1 text-sm">{problem}</p>
            </div>
          </div>
        ) : (
          <div className="bg-muted/30 prose prose-sm dark:prose-invert max-w-none overflow-auto rounded-md p-4 text-sm">
            {rendered ? (
              <ReactMarkdown remarkPlugins={[remarkGfm]}>{rendered}</ReactMarkdown>
            ) : (
              <p className="text-muted-foreground">{t('templateEditor.placeholder')}</p>
            )}
          </div>
        )}
      </CardContent>
    </Card>
  );
}
