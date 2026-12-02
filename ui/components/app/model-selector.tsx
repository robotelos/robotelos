// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

'use client';

import type { ComponentProps, ReactNode } from 'react';

import { Command, CommandEmpty, CommandGroup, CommandInput, CommandItem, CommandList } from '~/components/ui/command';
import { Dialog, DialogContent, DialogTitle, DialogTrigger } from '~/components/ui/dialog';
import { cn } from '~/lib/utils';

// A dialog to choose a model from a searchable list: the parts, which the caller puts together
// (components/model-selector.tsx). The dialog and the list are the shadcn `dialog` and `command`; what this module adds is
// the search (every typed word must be found in the texts of an item) and that an item hands back its own value.

/** Whether every word of the search is found, whatever the case, somewhere in the texts of an item. */
export function matchesModelSearch(search: string, texts: readonly string[]): boolean {
  const haystack = texts.join('\n').toLowerCase();
  return search
    .toLowerCase()
    .split(/\s+/)
    .filter(Boolean)
    .every((word) => haystack.includes(word));
}

/** The filter of the list (cmdk's `filter`): 1 keeps an item, 0 drops it. An item is searched by its value and its keywords. */
export function modelSearchFilter(value: string, search: string, keywords?: string[]): number {
  return matchesModelSearch(search, [value, ...(keywords ?? [])]) ? 1 : 0;
}

/** Up to two letters that stand for a provider: the first letters of the first two words of its name. */
export function providerInitials(provider: string): string {
  const words = provider.split(/[^\p{L}\p{N}]+/u).filter(Boolean);
  return (
    words
      .slice(0, 2)
      .map((word) => word[0]!.toUpperCase())
      .join('') || '?'
  );
}

export function ModelSelector(props: ComponentProps<typeof Dialog>) {
  return <Dialog {...props} />;
}

export function ModelSelectorTrigger(props: ComponentProps<typeof DialogTrigger>) {
  return <DialogTrigger {...props} />;
}

/** The dialog with the list in it. `title` names the dialog for a screen reader; it is not drawn. */
export function ModelSelectorContent({ className, title = 'Select a model', children }: { className?: string; title?: ReactNode; children: ReactNode }) {
  return (
    <DialogContent className={cn('max-w-[calc(100vw-2rem)] gap-0 overflow-hidden p-0', className)} aria-describedby={undefined}>
      <DialogTitle className="sr-only">{title}</DialogTitle>
      <Command filter={modelSearchFilter}>{children}</Command>
    </DialogContent>
  );
}

export function ModelSelectorInput(props: ComponentProps<typeof CommandInput>) {
  return <CommandInput {...props} />;
}

export function ModelSelectorList(props: ComponentProps<typeof CommandList>) {
  return <CommandList {...props} />;
}

export function ModelSelectorEmpty(props: ComponentProps<typeof CommandEmpty>) {
  return <CommandEmpty {...props} />;
}

export function ModelSelectorGroup(props: ComponentProps<typeof CommandGroup>) {
  return <CommandGroup {...props} />;
}

/**
 * One model. `value` is what `onSelect` is called with, exactly as given. `keywords` are the texts the search also looks
 * in: the name, the provider, the model id.
 */
export function ModelSelectorItem({
  value,
  onSelect,
  ...props
}: Omit<ComponentProps<typeof CommandItem>, 'value' | 'onSelect'> & { value: string; onSelect?: (value: string) => void }) {
  return <CommandItem value={value} onSelect={() => onSelect?.(value)} {...props} />;
}

/** A mark for the provider of a model, drawn from its name. Decoration: the name beside it is what is read. */
export function ModelSelectorLogo({ provider, className }: { provider: string; className?: string }) {
  return (
    <span
      aria-hidden="true"
      className={cn('bg-muted text-muted-foreground flex size-5 shrink-0 items-center justify-center rounded-sm text-[0.625rem] font-semibold', className)}
    >
      {providerInitials(provider)}
    </span>
  );
}

export function ModelSelectorName({ className, ...props }: ComponentProps<'span'>) {
  return <span className={cn('min-w-0 flex-1 truncate text-left', className)} {...props} />;
}
