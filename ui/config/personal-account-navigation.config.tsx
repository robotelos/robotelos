// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { Home, User } from 'lucide-react';

import { type NavigationConfig, NavigationConfigSchema } from '~/config/navigation-config.schema';

import pathsConfig from './paths.config';

const glyph = (Icon: typeof Home) => <Icon className="w-4" />;

// The sidebar of a personal account: the application home, then the profile settings.
const HOME = { label: 'common:routes.home', path: pathsConfig.app.home, end: true, Icon: glyph(Home) };
const PROFILE = { path: pathsConfig.app.personalAccountSettings, Icon: glyph(User), label: 'common:routes.profile' };

const sections = [
  { label: 'common:routes.application', children: [HOME] },
  { label: 'common:routes.settings', children: [PROFILE] },
] satisfies NavigationConfig['routes'];

export const personalAccountNavigationConfig = NavigationConfigSchema.parse({
  sidebarCollapsed: process.env.NEXT_PUBLIC_HOME_SIDEBAR_COLLAPSED,
  routes: sections,
});
