// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

'use client';

import { useFormContext, useWatch } from 'react-hook-form';
import { useTranslation } from 'react-i18next';

import { Button } from '~/components/ui/button';
import { Input } from '~/components/ui/input';
import { Label } from '~/components/ui/label';
import { translateFormError } from '~/lib/form-error';

import { type ListName, type NewRows, type PersonaFormValues, markAdded, markRemoved } from '../_lib/persona-form';

// The bound of every string list of PersonaSpec.
const MAX_ENTRIES = 64;

interface StringListFieldProps {
  name: ListName;
  /** The form's record of the rows added in this session; written here. */
  newRows: NewRows;
  label: string;
  testId: string;
  suggestions?: { value: string; label: string }[];
}

/** A list of strings as one input per entry, with rows that are added and removed. */
export function StringListField({ name, newRows, label, testId, suggestions }: StringListFieldProps) {
  const { t } = useTranslation('personas');
  const { control, setValue, getFieldState, formState } = useFormContext<PersonaFormValues>();
  const entries = useWatch({ control, name }) ?? [];
  const change = (next: string[]) => setValue(name, next, { shouldDirty: true, shouldValidate: true });
  const full = entries.length >= MAX_ENTRIES;
  const add = (value: string) => {
    markAdded(newRows, name, entries.length);
    change([...entries, value]);
  };
  const remove = (index: number) => {
    markRemoved(newRows, name, index);
    change(entries.filter((_, i) => i !== index));
  };

  return (
    <div role="group" aria-label={label} className="space-y-2">
      <Label>{label}</Label>
      {entries.map((entry, index) => {
        const error = getFieldState(`${name}.${index}`, formState).error?.message;
        return (
          // Entries have no identity of their own and the inputs are controlled, so the position is the key.
          <div key={index} className="space-y-1">
            <div className="flex gap-2">
              <Input
                value={entry}
                aria-label={`${label} ${index + 1}`}
                aria-invalid={Boolean(error)}
                data-test={`${testId}-input`}
                onChange={(event) => change(entries.map((old, i) => (i === index ? event.target.value : old)))}
              />
              <Button
                type="button"
                variant="outline"
                data-test={`${testId}-remove`}
                onClick={() => remove(index)}
              >
                {t('removeEntry')}
              </Button>
            </div>
            {error ? <p className="text-destructive text-sm">{translateFormError(error, t)}</p> : null}
          </div>
        );
      })}
      <div className="flex flex-wrap items-center gap-2">
        <Button type="button" variant="outline" size="sm" data-test={`${testId}-add`} disabled={full} onClick={() => add('')}>
          {t('addEntry')}
        </Button>
        {suggestions ? <span className="text-sm text-muted-foreground">{t('suggestions')}</span> : null}
        {suggestions?.map((suggestion) => (
          <Button
            key={suggestion.value}
            type="button"
            variant="secondary"
            size="sm"
            data-test={`persona-behavior-${suggestion.value}`}
            disabled={full || entries.includes(suggestion.value)}
            onClick={() => add(suggestion.value)}
          >
            {suggestion.label}
          </Button>
        ))}
      </div>
    </div>
  );
}
