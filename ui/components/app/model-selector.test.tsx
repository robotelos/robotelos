// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { renderToStaticMarkup } from 'react-dom/server';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import { ModelSelectorContent, ModelSelectorItem, ModelSelectorLogo, matchesModelSearch, modelSearchFilter, providerInitials } from './model-selector';

// What the list was given: there is no browser to type and click in, so the functions the list would call are called here.
const command = vi.hoisted(() => ({
  filter: undefined as undefined | ((value: string, search: string, keywords?: string[]) => number),
  items: [] as { value?: string; keywords?: string[]; disabled?: boolean; onSelect?: (value: string) => void }[],
}));

vi.mock('~/components/ui/command', () => ({
  Command: (props: { filter?: typeof command.filter; children: React.ReactNode }) => {
    command.filter = props.filter;
    return <div data-part="command">{props.children}</div>;
  },
  CommandInput: () => <input />,
  CommandList: ({ children }: { children: React.ReactNode }) => <div>{children}</div>,
  CommandEmpty: ({ children }: { children: React.ReactNode }) => <div>{children}</div>,
  CommandGroup: ({ children }: { children: React.ReactNode }) => <div>{children}</div>,
  CommandItem: (props: { value?: string; keywords?: string[]; disabled?: boolean; onSelect?: (value: string) => void; children: React.ReactNode }) => {
    command.items.push(props);
    return <div data-item={props.value}>{props.children}</div>;
  },
}));

vi.mock('~/components/ui/dialog', () => ({
  Dialog: ({ children }: { children: React.ReactNode }) => <div>{children}</div>,
  DialogTrigger: ({ children }: { children: React.ReactNode }) => <div>{children}</div>,
  DialogContent: ({ children }: { children: React.ReactNode }) => <div role="dialog">{children}</div>,
  DialogTitle: ({ children, className }: { children: React.ReactNode; className?: string }) => <h2 className={className}>{children}</h2>,
}));

beforeEach(() => {
  command.filter = undefined;
  command.items = [];
});

describe('matchesModelSearch', () => {
  const claude = ['Claude Sonnet', 'anthropic', 'claude-sonnet-4'];

  it('finds a model by its name, its provider or its model id, whatever the case', () => {
    expect(matchesModelSearch('sonnet', claude)).toBe(true);
    expect(matchesModelSearch('ANTHROPIC', claude)).toBe(true);
    expect(matchesModelSearch('sonnet-4', claude)).toBe(true);
  });

  it('wants every word of the search, each found anywhere', () => {
    expect(matchesModelSearch('anthropic sonnet', claude)).toBe(true);
    expect(matchesModelSearch('anthropic gpt', claude)).toBe(false);
  });

  it('matches everything while nothing is typed', () => {
    expect(matchesModelSearch('', claude)).toBe(true);
    expect(matchesModelSearch('   ', claude)).toBe(true);
  });

  it('does not find a model by letters that are in none of its texts', () => {
    expect(matchesModelSearch('gpt', claude)).toBe(false);
  });
});

describe('modelSearchFilter', () => {
  it('keeps an item whose value or keywords match and drops the others', () => {
    expect(modelSearchFilter('3f2a', 'sonnet', ['Claude Sonnet'])).toBe(1);
    expect(modelSearchFilter('3f2a', '3f2', undefined)).toBe(1);
    expect(modelSearchFilter('3f2a', 'gpt', ['Claude Sonnet'])).toBe(0);
  });
});

describe('ModelSelectorContent', () => {
  it('searches the list with the filter of this module, and names the dialog for a screen reader', () => {
    const html = renderToStaticMarkup(<ModelSelectorContent title="Choose a model">list</ModelSelectorContent>);
    expect(command.filter).toBe(modelSearchFilter);
    expect(html).toMatch(/<h2 class="sr-only">Choose a model<\/h2>/);
  });
});

describe('ModelSelectorItem', () => {
  it('hands the value of the chosen item to the caller, not the text the list matched', () => {
    const onSelect = vi.fn();
    renderToStaticMarkup(
      <ModelSelectorItem value="Model-ID-1" keywords={['Claude Sonnet']} onSelect={onSelect}>
        Claude Sonnet
      </ModelSelectorItem>,
    );
    expect(command.items[0]!.keywords).toEqual(['Claude Sonnet']);
    command.items[0]!.onSelect!('model-id-1');
    expect(onSelect).toHaveBeenCalledExactlyOnceWith('Model-ID-1');
  });

  it('tells the list that an item cannot be chosen', () => {
    renderToStaticMarkup(<ModelSelectorItem value="a" disabled>A</ModelSelectorItem>);
    expect(command.items[0]!.disabled).toBe(true);
  });
});

describe('ModelSelectorLogo', () => {
  it('stands for a provider with its initials', () => {
    expect(providerInitials('openai')).toBe('O');
    expect(providerInitials('azure-openai')).toBe('AO');
    expect(providerInitials('google vertex ai')).toBe('GV');
    expect(providerInitials('')).toBe('?');
  });

  it('is decoration: the name of the model beside it is what is read', () => {
    const html = renderToStaticMarkup(<ModelSelectorLogo provider="anthropic" />);
    expect(html).toMatch(/^<span[^>]*aria-hidden="true"[^>]*>A<\/span>$/);
  });
});
