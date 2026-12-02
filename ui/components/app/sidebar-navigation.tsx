// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

'use client';

import { useState, useId } from 'react';

import Link from 'next/link';

import { usePathname } from 'next/navigation';

// Icon for the fold arrow of collapsible groups.
import { ChevronDown } from 'lucide-react';

import { useTranslation } from 'react-i18next';

// Sidebar parts of the component library.
import { SidebarGroup, SidebarGroupContent, SidebarGroupLabel, SidebarMenu, SidebarMenuButton, SidebarMenuItem, useSidebar } from '~/components/ui/sidebar';

// Shape of the navigation configuration.
import type { NavigationConfig, NavigationEntry, NavigationGroup } from '~/config/navigation-config.schema';

import { cn } from '~/lib/utils';

// Which entry is current and which groups start open.
import { groupStartsOpen, currentNavigationPath } from './navigation-state';

/**
 * Renders a navigation configuration inside a sidebar: a section per route
 * group and a link per entry, with the entry of the open page marked current.
 * Labels and descriptions are i18n keys.
 */
export function SidebarNavigation({ config }: { config: NavigationConfig }) {
  const pathname = usePathname() ?? '';
  const currentPath = currentNavigationPath(config.routes, pathname);

  return (
    <>
      {config.routes.map((group) => (
        <GroupSection key={group.label} group={group} currentPath={currentPath} />
      ))}
    </>
  );
}

type GroupSectionProps = { group: NavigationGroup; currentPath: string | undefined };

function GroupSection({ group, currentPath }: GroupSectionProps) {
  const { t } = useTranslation();
  const headingId = useId();
  const bodyId = useId();
  const [expanded, setExpanded] = useState(() => groupStartsOpen(group, currentPath));

  const title = t(group.label, { defaultValue: group.label });

  // The group is named by its visible heading, or by an attribute when the heading is hidden.
  const naming = group.hideLabel ? { 'aria-label': title } : { 'aria-labelledby': headingId };

  let heading = null;
  if (!group.hideLabel && group.collapsible) {
    heading = (
      <SidebarGroupLabel asChild>
        <button
          type="button"
          id={headingId}
          className="w-full justify-between"
          aria-expanded={expanded}
          aria-controls={bodyId}
          onClick={() => setExpanded(!expanded)}
        >
          {title}
          <ChevronDown aria-hidden className={cn('transition-transform', !expanded && '-rotate-90')} />
        </button>
      </SidebarGroupLabel>
    );
  } else if (!group.hideLabel) {
    heading = <SidebarGroupLabel id={headingId}>{title}</SidebarGroupLabel>;
  }

  return (
    <SidebarGroup role="group" {...naming}>
      {heading}

      {expanded && (
        <SidebarGroupContent id={bodyId}>
          <SidebarMenu>
            {group.children.map((entry) => (
              <EntryLink key={entry.path} entry={entry} isCurrent={entry.path === currentPath} />
            ))}
          </SidebarMenu>
        </SidebarGroupContent>
      )}
    </SidebarGroup>
  );
}

function EntryLink({ entry, isCurrent }: { entry: NavigationEntry; isCurrent: boolean }) {
  const { t } = useTranslation();
  const { state, isMobile, setOpenMobile } = useSidebar();

  const title = t(entry.label, { defaultValue: entry.label });
  const hint = entry.description ? t(entry.description, { defaultValue: '' }) : '';

  // A sidebar folded to icons shows no names, so its tooltip carries the name.
  // A wide one only needs the tooltip for what the name does not say.
  const iconsOnly = state === 'collapsed' && !isMobile;

  const tooltip = {
    hidden: !iconsOnly && !hint,
    children: (
      <span className="flex max-w-56 flex-col gap-0.5">
        {iconsOnly && <span className="font-medium">{title}</span>}
        {hint && <span>{hint}</span>}
      </span>
    ),
  };

  return (
    <SidebarMenuItem>
      <SidebarMenuButton asChild isActive={isCurrent} tooltip={tooltip}>
        {/* On a phone the sidebar is a sheet over the page, so following a link closes it. */}
        <Link
          href={entry.path}
          aria-current={isCurrent ? 'page' : undefined}
          onClick={() => setOpenMobile(false)}
        >
          {entry.Icon}
          <span>{title}</span>
        </Link>
      </SidebarMenuButton>
    </SidebarMenuItem>
  );
}
