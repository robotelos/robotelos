// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

'use client';

import { Monitor, Moon, Sun, SunMoon } from 'lucide-react';
import { useTheme } from 'next-themes';

import { Trans } from '~/components/app/trans';
import {
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuSub,
  DropdownMenuSubContent,
  DropdownMenuSubTrigger,
} from '~/components/ui/dropdown-menu';

// Theme names understood by next-themes. The labels are the keys
// common:lightTheme, common:darkTheme and common:systemTheme.
const THEME_OPTIONS = [
  { value: 'light', Icon: Sun },
  { value: 'dark', Icon: Moon },
  { value: 'system', Icon: Monitor },
] as const;

/**
 * Theme picker as a sub-menu: render it inside a `DropdownMenuContent`.
 * next-themes stores and applies the choice, nothing is kept here.
 */
export function SubMenuModeToggle() {
  const { theme, setTheme } = useTheme();

  return (
    <DropdownMenuSub>
      <DropdownMenuSubTrigger className="gap-2">
        <SunMoon className="h-5" aria-hidden="true" />
        <Trans i18nKey="common:theme" defaults="Theme" />
      </DropdownMenuSubTrigger>

      <DropdownMenuSubContent>
        <DropdownMenuRadioGroup value={theme} onValueChange={setTheme}>
          {THEME_OPTIONS.map((option) => (
            <DropdownMenuRadioItem
              key={option.value}
              value={option.value}
              data-test={`theme-${option.value}`}
            >
              <option.Icon className="h-4" aria-hidden="true" />
              <Trans i18nKey={`common:${option.value}Theme`} />
            </DropdownMenuRadioItem>
          ))}
        </DropdownMenuRadioGroup>
      </DropdownMenuSubContent>
    </DropdownMenuSub>
  );
}
