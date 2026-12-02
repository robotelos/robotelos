'use client';

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { Loading } from '~/components/app/loading';
import authConfig from '~/config/auth.config';
import featureFlags from '~/config/feature-flags.config';
import pathsConfig from '~/config/paths.config';

import {
  PersonalAccountSettingsContainer,
  type PersonalAccountSettingsFeatures,
} from './account-settings-container';
import { usePersonalAccountSettingsUserId } from './use-settings-user-id';

const { providers } = authConfig;

// Which settings cards the signed-in person gets, from the auth and feature configuration.
function featuresFor(overrides?: Partial<PersonalAccountSettingsFeatures>): PersonalAccountSettingsFeatures {
  return {
    showLinkEmailOption: providers.password || providers.magicLink || providers.otp,
    enableIdentitySettings: !providers.password,
    enablePasswordUpdate: providers.password,
    enableAccountLinking: authConfig.enableIdentityLinking,
    enableAccountDeletion: featureFlags.enableAccountDeletion,
    ...overrides,
  };
}

const paths = {
  callback: `${pathsConfig.auth.callback}?next=${encodeURIComponent(pathsConfig.app.personalAccountSettings)}`,
};

export function PersonalAccountSettingsShell({
  userId,
  features,
}: {
  userId?: string;
  features?: Partial<PersonalAccountSettingsFeatures>;
}) {
  const resolved = usePersonalAccountSettingsUserId(userId);

  if (!resolved) return <Loading className="min-h-[40vh]" />;

  return (
    <PersonalAccountSettingsContainer
      paths={paths}
      userId={resolved}
      providers={providers.oAuth}
      features={featuresFor(features)}
    />
  );
}
