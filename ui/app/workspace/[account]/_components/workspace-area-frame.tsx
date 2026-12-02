'use client';

import type { ReactNode } from 'react';

import { usePathname } from 'next/navigation';
import { useTranslation } from 'react-i18next';


import {
  SectionFrame,
  type SectionFrameSearchLabels,
} from '~/components/section-frame';
import { areaFramedHrefs, type WorkspaceArea } from '../_lib/workspace-areas';

export interface FramedArea {
  id: string;
  title: string;
  sections: WorkspaceArea['sections'];
  /**
   * Settings frames its sub-pages too (#1284). A library frames only its
   * lists: an editor (a prompt, a skill, a workflow) keeps the full width.
   */
  framesSubpages: boolean;
  /** Pages inside the area that need the full width. */
  unframedHrefs?: readonly string[];
  /** More list pages framed exactly, reached by a tab or link (MCP → Tools). */
  alsoFrames?: readonly string[];
}

function normalize(path: string) {
  const withoutQuery = path.split(/[?#]/)[0] ?? '';
  return withoutQuery.length > 1 && withoutQuery.endsWith('/')
    ? withoutQuery.slice(0, -1)
    : withoutQuery;
}

/** The area whose frame a page belongs in, if any. */
export function pickWorkspaceArea(
  pathname: string,
  areas: readonly FramedArea[],
): FramedArea | undefined {
  const path = normalize(pathname);

  return areas.find((area) => {
    const hrefs = area.sections.flatMap((s) => s.items.map((i) => i.href));
    if (isPathWithin(area.unframedHrefs ?? [], path)) return false;
    return area.framesSubpages
      ? isPathWithin(hrefs, path)
      : hrefs.includes(path) || (area.alsoFrames ?? []).includes(path);
  });
}

/**
 * Puts an area's grouped menu beside its pages (#1284, #1283) and leaves
 * every other page alone. It sits in the workspace layout, around the page,
 * rather than in a layout per folder: the workspace's loading boundary is
 * below it, so the menu stays on screen while the next page loads.
 */
export function WorkspaceAreaFrame(props: {
  areas: readonly WorkspaceArea[];
  /** Every area menu can be searched (#1806). */
  search: SectionFrameSearchLabels;
  children: ReactNode;
}) {
  const { t } = useTranslation();
  const areas: FramedArea[] = props.areas.map((area) => ({
    ...area,
    title: t(area.title, { defaultValue: area.title }),
    sections: area.sections.map((section) => ({
      ...section,
      label: t(section.label, { defaultValue: section.label }),
      items: section.items.map((item) => ({
        ...item,
        label: t(item.label, { defaultValue: item.label }),
      })),
    })),
    framesSubpages: area.id === 'settings',
    ...(area.id === 'resources' ? { alsoFrames: areaFramedHrefs(area.sections) } : {}),
  }));
  const area = pickWorkspaceArea(usePathname() ?? '', areas);

  if (!area) {
    return <>{props.children}</>;
  }

  return (
    <SectionFrame
      title={area.title}
      sections={area.sections}
      search={props.search}
    >
      {props.children}
    </SectionFrame>
  );
}

/** Whether the current path is one of `paths`, or below one of them. Plain strings: the config crosses from server to client. */
function isPathWithin(paths: readonly string[] | undefined, currentPath: string): boolean {
  const current = currentPath.split('?')[0] ?? '';
  return (paths ?? []).some((path) => current === path || current.startsWith(`${path}/`));
}
