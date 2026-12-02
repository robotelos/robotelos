/**
 * Where a page sits, as the parts of its path bar (#1800). A plain module, no
 * React: which parts a page's own list becomes is decided here and tested
 * without rendering.
 */

/** What a page says about its path: the places above it, then itself. */
export interface PathItem {
  label: string;
  href?: string;
}

export type PathCrumb =
  | { kind: 'link'; label: string; href: string }
  | { kind: 'text'; label: string }
  | { kind: 'current'; label: string };

/**
 * The last item is the page you are on. Before it:
 * - a place with a link stays a link, unless the next place leads to the same
 *   page ("Automation" and "Tasks" both opening the task list): then only the
 *   nearer one is kept;
 * - a menu group's name that links only to the workspace home ("Agents" above
 *   a skill) is left out: the workspace itself already starts the path;
 * - a place shown without a link stays, as text: a page leaves the link out
 *   on purpose for someone who may not open it ("Settings" above Secrets).
 */
export function pathCrumbsOf(
  items: readonly PathItem[],
  options: { homeHref?: string },
): PathCrumb[] {
  const lastIndex = items.length - 1;

  return items.flatMap((item, index): PathCrumb[] => {
    if (index === lastIndex) return [{ kind: 'current', label: item.label }];
    if (!item.href) return [{ kind: 'text', label: item.label }];
    if (item.href === options.homeHref) return [];
    if (item.href === items[index + 1]?.href) return [];
    return [{ kind: 'link', label: item.label, href: item.href }];
  });
}
