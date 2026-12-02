// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { renderToStaticMarkup } from 'react-dom/server';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { TableFilterSelect, TableFilterText, TableFiltersBar, TableFiltersClear } from './table-filters';

const location = vi.hoisted(() => ({ pathname: '/workspace/acme/mcp', search: '' }));
const router = vi.hoisted(() => ({ push: vi.fn(), replace: vi.fn() }));
// What the controls were given: there is no browser here, so their own handlers are called instead of typing and clicking.
const select = vi.hoisted(() => ({ value: undefined as string | undefined, choose: (_: string) => {} }));
const input = vi.hoisted(() => ({ type: (_: string) => {}, press: (_: string) => {} }));

vi.mock('next/navigation', () => ({
  usePathname: () => location.pathname,
  useSearchParams: () => new URLSearchParams(location.search),
  useRouter: () => router,
}));

vi.mock('~/components/ui/select', () => ({
  Select: (props: { value?: string; onValueChange: (value: string) => void; children: React.ReactNode }) => {
    select.value = props.value;
    select.choose = props.onValueChange;
    return <div>{props.children}</div>;
  },
  SelectTrigger: ({ children, ...rest }: { children: React.ReactNode }) => <button {...rest}>{children}</button>,
  SelectValue: ({ placeholder }: { placeholder?: string }) => <span data-placeholder={placeholder} />,
  SelectContent: ({ children }: { children: React.ReactNode }) => <ul>{children}</ul>,
  SelectItem: ({ value, children }: { value: string; children: React.ReactNode }) => <li data-value={value}>{children}</li>,
}));

vi.mock('~/components/ui/input', () => ({
  Input: ({ onChange, onKeyDown, ...rest }: React.ComponentProps<'input'>) => {
    let typed = '';
    input.type = (value) => {
      typed = value;
      onChange?.({ target: { value }, currentTarget: { value } } as never);
    };
    input.press = (key) => onKeyDown?.({ key, currentTarget: { value: typed }, preventDefault: () => {} } as never);
    return <input {...rest} />;
  },
}));

function render(node: React.ReactNode, search = '') {
  location.search = search;
  return renderToStaticMarkup(node);
}

const statuses = [
  { value: 'healthy', label: 'Healthy' },
  { value: 'degraded', label: 'Degraded' },
];

beforeEach(() => {
  vi.useFakeTimers();
});

afterEach(() => {
  vi.useRealTimers();
  router.push.mockReset();
  router.replace.mockReset();
});

describe('TableFiltersBar', () => {
  it('lays its filters out with the classes of the caller', () => {
    const html = render(
      <TableFiltersBar className="flex gap-4">
        <span>inside</span>
      </TableFiltersBar>,
    );
    expect(html).toMatch(/<div[^>]*class="[^"]*flex gap-4[^"]*"[^>]*><span>inside<\/span><\/div>/);
  });
});

describe('TableFilterText', () => {
  it('starts with the text of its parameter in the URL, and is named by its placeholder', () => {
    const html = render(<TableFilterText paramName="query" placeholder="Search servers..." className="max-w-md" />, 'tab=servers&query=echo');
    expect(html).toContain('value="echo"');
    expect(html).toContain('placeholder="Search servers..."');
    expect(html).toContain('aria-label="Search servers..."');
    expect(html).toMatch(/class="[^"]*max-w-md/);
  });

  it('waits until the typing has paused, then writes the text into the URL once, without a new history entry', () => {
    render(<TableFilterText paramName="query" placeholder="Search" />, 'tab=servers&page=2');
    input.type('e');
    vi.advanceTimersByTime(200);
    input.type('ec');
    vi.advanceTimersByTime(200);
    expect(router.replace).not.toHaveBeenCalled();

    vi.advanceTimersByTime(200);
    expect(router.replace).toHaveBeenCalledOnce();
    expect(router.replace).toHaveBeenCalledWith('/workspace/acme/mcp?tab=servers&query=ec', { scroll: false });
    expect(router.push).not.toHaveBeenCalled();
  });

  it('writes the text at once on Enter, and not a second time when the pause ends', () => {
    render(<TableFilterText paramName="query" placeholder="Search" />);
    input.type('echo');
    input.press('Enter');
    expect(router.replace).toHaveBeenCalledWith('/workspace/acme/mcp?query=echo', { scroll: false });
    vi.advanceTimersByTime(1000);
    expect(router.replace).toHaveBeenCalledOnce();
  });

  it('removes its parameter when the text is cleared', () => {
    render(<TableFilterText paramName="query" placeholder="Search" />, 'query=echo&status=healthy');
    input.type('');
    vi.runAllTimers();
    expect(router.replace).toHaveBeenCalledWith('/workspace/acme/mcp?status=healthy', { scroll: false });
  });

  it('does not navigate when the text is what the URL already has', () => {
    render(<TableFilterText paramName="query" placeholder="Search" />, 'query=echo');
    input.type('echo ');
    vi.runAllTimers();
    expect(router.replace).not.toHaveBeenCalled();
  });
});

describe('TableFilterText, Escape', () => {
  it('clears the filter at once', () => {
    render(<TableFilterText paramName="query" placeholder="Search" />, 'tab=a&query=echo&page=2');
    input.type('echo');
    input.press('Escape');
    expect(router.replace).toHaveBeenCalledExactlyOnceWith('/workspace/acme/mcp?tab=a', { scroll: false });
  });
});

describe('TableFiltersClear', () => {
  it('is not shown while none of its filters has a value', () => {
    expect(render(<TableFiltersClear paramNames={['query', 'status']} />, 'tab=servers&page=2')).toBe('');
  });

  it('is a button with a name while one of its filters has a value', () => {
    const html = render(<TableFiltersClear paramNames={['query', 'status']} />, 'status=healthy');
    expect(html).toMatch(/<button[^>]*type="button"[^>]*>Clear filters<\/button>/);
  });
});

describe('TableFilterSelect', () => {
  it('offers every option, and before them the choice that filters nothing, named by the placeholder', () => {
    const html = render(<TableFilterSelect paramName="status" options={statuses} placeholder="All Statuses" className="w-[180px]" />);
    const items = [...html.matchAll(/<li data-value="([^"]*)">([^<]*)<\/li>/g)].map((m) => [m[1], m[2]]);
    expect(items).toEqual([
      ['__all__', 'All Statuses'],
      ['healthy', 'Healthy'],
      ['degraded', 'Degraded'],
    ]);
    expect(html).toContain('data-placeholder="All Statuses"');
    expect(html).toMatch(/<button[^>]*aria-label="All Statuses"/);
    expect(html).toMatch(/<button[^>]*class="[^"]*w-\[180px\]/);
  });

  it('shows the option of the URL, and the placeholder when the URL has none or one that is not offered', () => {
    render(<TableFilterSelect paramName="status" options={statuses} placeholder="All" />, 'status=degraded');
    expect(select.value).toBe('degraded');
    render(<TableFilterSelect paramName="status" options={statuses} placeholder="All" />);
    expect(select.value).toBe('');
    render(<TableFilterSelect paramName="status" options={statuses} placeholder="All" />, 'status=bogus');
    expect(select.value).toBe('');
  });

  it('writes the chosen option into the URL and goes back to the first page', () => {
    render(<TableFilterSelect paramName="status" options={statuses} placeholder="All" />, 'tab=servers&page=3');
    select.choose('healthy');
    expect(router.push).toHaveBeenCalledWith('/workspace/acme/mcp?tab=servers&status=healthy', { scroll: false });
  });

  it('removes its parameter when the choice that filters nothing is taken', () => {
    render(<TableFilterSelect paramName="status" options={statuses} placeholder="All" />, 'status=healthy&query=echo');
    select.choose('__all__');
    expect(router.push).toHaveBeenCalledWith('/workspace/acme/mcp?query=echo', { scroll: false });
  });

  it('does not navigate when the option of the URL is chosen again', () => {
    render(<TableFilterSelect paramName="status" options={statuses} placeholder="All" />, 'status=healthy');
    select.choose('healthy');
    expect(router.push).not.toHaveBeenCalled();
  });
});
