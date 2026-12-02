'use client';

import { z } from 'zod';
import { useMemo } from 'react';
import { Button } from '~/components/ui/button';
import { zodResolver } from '@hookform/resolvers/zod';
import { Form } from '~/components/ui/form';
import { useForm } from 'react-hook-form';
import { type JsonSchemaNode, normalizeJsonSchema } from '../_lib/json-schema';
import { jsonSchemaToZod } from '../_lib/json-schema-to-zod';
import { JsonSchemaFormField } from './json-schema-form-field';

interface JsonSchemaFormProps {
  schema: JsonSchemaNode;
  onSubmit: (values: Record<string, unknown>) => Promise<void> | void;
  defaultValues?: Record<string, unknown>;
  isSubmitting?: boolean;
  /** Not yet allowed to submit, e.g. a tool that needs a confirmation first. */
  disabled?: boolean;
  className?: string;
}

export function JsonSchemaForm({
  schema,
  onSubmit,
  defaultValues,
  isSubmitting,
  disabled,
  className,
}: JsonSchemaFormProps) {
  const normalizedSchema = useMemo(() => normalizeJsonSchema(schema), [schema]);

  const zodSchema = useMemo(() => {
    const result = jsonSchemaToZod(normalizedSchema);
    return result instanceof z.ZodObject ? result : z.object({});
  }, [normalizedSchema]);

  const form = useForm<z.infer<typeof zodSchema>>({
    resolver: zodResolver(zodSchema),
    defaultValues: (defaultValues ?? {}) as z.infer<typeof zodSchema>,
  });

  const handleSubmit = form.handleSubmit(async (values) => {
    await onSubmit(values);
  });

  const properties = normalizedSchema?.properties ?? {};

  if (!Object.keys(properties).length) {
    return (
      <Form {...form}>
        <form onSubmit={handleSubmit} className={className}>
          <Button
            type="submit"
            disabled={isSubmitting || disabled}
            data-test="mcp-tool-execute"
          >
            {isSubmitting ? 'Executing...' : 'Execute'}
          </Button>
        </form>
      </Form>
    );
  }

  return (
    <Form {...form}>
      <form onSubmit={handleSubmit} className={className ?? 'space-y-6'}>
        {Object.entries(properties).map(([key, value]) => {
          const node = (value ?? {}) as JsonSchemaNode;
          const required = Boolean(normalizedSchema?.required?.includes(key));
          return (
            <JsonSchemaFormField
              key={key}
              name={key}
              schema={node}
              required={required}
            />
          );
        })}

        <div className="justify-end flex">
          <Button
            type="submit"
            disabled={isSubmitting || disabled}
            data-test="mcp-tool-execute"
          >
            {isSubmitting ? 'Executing...' : 'Execute'}
          </Button>
        </div>
      </form>
    </Form>
  );
}
