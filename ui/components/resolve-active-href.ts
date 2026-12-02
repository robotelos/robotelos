/**
 * Which menu entry a URL belongs to. A plain module, so a server page can ask
 * it too; the section frame re-exports it.
 */

function normalizePath(path: string) {
  const withoutQuery = path.split(/[?#]/)[0] ?? '';

  return withoutQuery.length > 1 && withoutQuery.endsWith('/')
    ? withoutQuery.slice(0, -1)
    : withoutQuery;
}

/**
 * The item a page belongs to: the item's own URL, or one below it — the most
 * specific one when items nest (service accounts live below the workspace
 * details' URL and are their own item).
 */
export function resolveActiveHref(
  pathname: string,
  hrefs: readonly string[],
): string | undefined {
  const current = normalizePath(pathname);

  return hrefs
    .filter((href) => current === href || current.startsWith(`${href}/`))
    .sort((a, b) => b.length - a.length)[0];
}
