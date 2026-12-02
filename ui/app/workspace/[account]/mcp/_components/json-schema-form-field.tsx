'use client';

import { Fragment } from 'react';

import { Plus, Trash2 } from 'lucide-react';
import {
  ControllerRenderProps,
  useFieldArray,
  useFormContext,
} from 'react-hook-form';
import { useTranslation } from 'react-i18next';

import { Button } from '~/components/ui/button';
import {
  FormControl,
  FormDescription,
  FormField,
  FormItem,
  FormLabel,
} from '~/components/ui/form';
import { FormMessage } from '~/components/app/form-message';
import { Input } from '~/components/ui/input';
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '~/components/ui/select';
import { Switch } from '~/components/ui/switch';
import { Textarea } from '~/components/ui/textarea';

import type { JsonSchemaNode } from '../_lib/json-schema';

interface JsonSchemaFormFieldProps {
  name: string;
  schema: JsonSchemaNode;
  required?: boolean;
  isArrayItem?: boolean;
}

export function JsonSchemaFormField({
  name,
  schema,
  required,
  isArrayItem,
}: JsonSchemaFormFieldProps) {
  const { control } = useFormContext();
  const fieldSchema = schema ?? {};
  const type = fieldSchema.type ?? inferType(fieldSchema) ?? 'string';
  const schemaTitle =
    typeof fieldSchema.title === 'string' ? fieldSchema.title.trim() : '';
  const labelKey = schemaTitle || (name.split('.').pop() ?? name);

  return (
    <FormField
      control={control}
      name={name}
      render={({ field }) => (
        <FormItem>
          {!isArrayItem && (
            <FormLabel>
              <LabelContent label={labelKey} required={required} />
            </FormLabel>
          )}
          {renderField(type, fieldSchema, field)}
          {fieldSchema.description ? (
            <FormDescription>{fieldSchema.description}</FormDescription>
          ) : null}
          <FormMessage />
        </FormItem>
      )}
    />
  );
}

function LabelContent({
  label,
  required,
}: {
  label: string;
  required?: boolean;
}) {
  const formatted = formatLabel(label);
  return (
    <span className="flex items-center gap-1">
      {formatted}
      {required ? <span className="text-destructive">*</span> : null}
    </span>
  );
}

function formatLabel(label: string) {
  const trimmedLabel = label.trim().replace(/\s+/g, ' ');
  if (trimmedLabel.includes(' ')) {
    return trimmedLabel;
  }

  return label
    .replace(/([a-z0-9])([A-Z])/g, '$1 $2')
    .replace(/[_-]+/g, ' ')
    .replace(/\s+/g, ' ')
    .trim()
    .replace(/\b\w/g, (char) => char.toUpperCase());
}

function renderField(
  type: string,
  schema: JsonSchemaNode,
  field: ControllerRenderProps,
) {
  switch (type) {
    case 'string':
      return <StringField field={field} schema={schema} />;
    case 'number':
      return <NumberField field={field} schema={schema} />;
    case 'integer':
      return <NumberField field={field} schema={schema} integer />;
    case 'boolean':
      return <BooleanField field={field} />;
    case 'array':
      return <ArrayField name={field.name} schema={schema} />;
    case 'object':
      return (
        <div className="bg-muted/30 space-y-4 rounded-md border p-4">
          {Object.entries(schema.properties ?? {}).map(([key, value]) => {
            const childSchema = (value ?? {}) as JsonSchemaNode;
            const childRequired = Array.isArray(schema.required)
              ? schema.required.includes(key)
              : false;

            return (
              <Fragment key={key}>
                <JsonSchemaFormField
                  name={`${field.name}.${key}`}
                  schema={childSchema}
                  required={childRequired}
                />
              </Fragment>
            );
          })}
        </div>
      );
    default:
      return (
        <FormControl>
          <Input placeholder={schema.description} {...field} />
        </FormControl>
      );
  }
}

function StringField({
  field,
  schema,
}: {
  field: ControllerRenderProps;
  schema: JsonSchemaNode;
}) {
  if (schema.enum && schema.enum.length > 0) {
    const options = schema.enum as Array<string | number | boolean>;
    return (
      <Select
        onValueChange={field.onChange}
        value={field.value ?? schema.default ?? undefined}
      >
        <FormControl>
          <SelectTrigger className="w-full">
            <SelectValue placeholder="Select value" />
          </SelectTrigger>
        </FormControl>
        <SelectContent>
          {options.map((option) => (
            <SelectItem key={String(option)} value={String(option)}>
              {String(option)}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
    );
  }

  const shouldUseTextarea = Boolean(
    schema.description?.match(/instructions|content|description/i),
  );
  const inputType = schema.format === 'date' ? 'date' : 'text';

  if (shouldUseTextarea) {
    return (
      <FormControl>
        <Textarea rows={4} placeholder={schema.description} {...field} />
      </FormControl>
    );
  }

  return (
    <FormControl>
      <Input type={inputType} placeholder={schema.description} {...field} />
    </FormControl>
  );
}

function NumberField({
  field,
  schema,
  integer,
}: {
  field: ControllerRenderProps;
  schema: JsonSchemaNode;
  integer?: boolean;
}) {
  return (
    <FormControl>
      <Input
        type="number"
        step={integer ? 1 : 'any'}
        min={schema.minimum}
        max={schema.maximum}
        placeholder={schema.description}
        {...field}
      />
    </FormControl>
  );
}

function BooleanField({ field }: { field: ControllerRenderProps }) {
  return (
    <FormControl>
      <Switch checked={field.value ?? false} onCheckedChange={field.onChange} />
    </FormControl>
  );
}

function ArrayField({
  name,
  schema,
}: {
  name: string;
  schema: JsonSchemaNode;
}) {
  const { control } = useFormContext();
  const { t } = useTranslation('mcp');

  const itemSchema = (schema.items ?? {}) as JsonSchemaNode;
  const { fields, append, remove } = useFieldArray({ control, name });

  const handleAdd = () => {
    append(itemSchema.default ?? getDefaultValueForType(itemSchema.type));
  };

  return (
    <div className="space-y-3">
      {fields.length === 0 ? (
        <p className="text-sm text-muted-foreground">
          {t('arrayEmptyState', {
            defaultValue: 'No entries yet. Add one to get started.',
          })}
        </p>
      ) : null}
      {fields.map((fieldItem, index) => (
        <div key={fieldItem.id} className="flex items-start gap-2">
          <div className="flex-1">
            <JsonSchemaFormField
              name={`${name}.${index}`}
              schema={itemSchema}
              isArrayItem
            />
          </div>
          <Button
            type="button"
            variant="ghost"
            size="icon"
            className="mt-2"
            onClick={() => remove(index)}
          >
            <Trash2 className="size-4" />
          </Button>
        </div>
      ))}
      <Button type="button" variant="outline" size="sm" onClick={handleAdd}>
        <Plus className="size-4 mr-2" />
        {t('addItem', { defaultValue: 'Add item' })}
      </Button>
    </div>
  );
}

function getDefaultValueForType(type: string | undefined) {
  switch (type) {
    case 'string':
      return '';
    case 'number':
    case 'integer':
      return 0;
    case 'boolean':
      return false;
    case 'object':
      return {};
    case 'array':
      return [];
    default:
      return undefined;
  }
}

function inferType(schema: JsonSchemaNode): string | undefined {
  if (schema.type) return schema.type;
  if (schema.properties) return 'object';
  if (schema.items) return 'array';
  if (schema.enum) {
    const value = schema.enum[0];
    const valueType = typeof value;
    if (
      valueType === 'string' ||
      valueType === 'number' ||
      valueType === 'boolean'
    ) {
      return 'string';
    }
  }
  return undefined;
}
