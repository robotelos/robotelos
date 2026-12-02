/**
 * What a section menu shows for what you type in its search (#1806). A plain
 * module: the menu filters as you type, and the rule is tested on its own.
 */

/**
 * Lower case, without accents: "Identität" and "identitat" are one word. Only
 * combining marks go; a spacing "^" typed on its own is a character.
 */
function searchable(text: string): string {
  return text.normalize('NFD').replace(/\p{M}/gu, '').toLowerCase();
}

/**
 * The groups and items that match `query`: an item whose name contains it, or
 * every item of a group whose name does. A group left with no item is left
 * out. With nothing typed, the menu as it is.
 */
export function filterSections<
  Section extends { label: string; items: ReadonlyArray<{ label: string }> },
>(sections: readonly Section[], query: string): readonly Section[] {
  const wanted = searchable(query.trim());
  if (!wanted) return sections;

  return sections.flatMap((section) => {
    if (searchable(section.label).includes(wanted)) return [section];
    const items = section.items.filter((item) =>
      searchable(item.label).includes(wanted),
    );
    return items.length > 0 ? [{ ...section, items }] : [];
  });
}
