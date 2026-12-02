// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

'use client';

import type { ComponentProps } from 'react';

import { useTranslation } from 'react-i18next';

import { useFormField } from '~/components/ui/form';

import { translateFormError } from '~/lib/form-error';
import { cn } from '~/lib/utils';

type FormMessageProps = ComponentProps<'p'>;

/**
 * Error line under a form field. The schemas use i18n keys as zod messages,
 * so a text message is translated before it is shown.
 */
export function FormMessage({ className, children, ...rest }: FormMessageProps) {
  const field = useFormField();
  const { t } = useTranslation();

  const content = field.error ? String(field.error.message ?? '') : children;
  if (!content) return null;

  return (
    <p
      {...rest}
      id={field.formMessageId}
      data-slot="form-message"
      className={cn('text-destructive text-sm', className)}
    >
      {typeof content === 'string' ? translateFormError(content, t) : content}
    </p>
  );
}
