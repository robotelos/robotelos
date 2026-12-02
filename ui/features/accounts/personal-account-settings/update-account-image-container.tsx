'use client';

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import {
  ProfileAvatar,
} from '~/components/app/profile-avatar';
import {
  Trans,
} from '~/components/app/trans';

import {
  type PersonalAccountData,
} from '../hooks/use-personal-account-data';

import {
  UpdateAccountImageFormContainer,
} from './update-account-image-form-container';

export function UpdateAccountImageContainer({
  user,
  ownerUserId,
}: {
  user: PersonalAccountData;
  ownerUserId: string;
}) {
  const displayName = user.name ?? ownerUserId;

  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-col gap-4 sm:flex-row sm:items-start">
        <ProfileAvatar
          className="size-20 rounded-md"
          fallbackClassName="rounded-md text-lg"
          displayName={displayName}
          pictureUrl={user.picture_url}
        />
        <div className="flex min-w-0 flex-1 flex-col space-y-1">
          <span className="text-sm font-medium">
            <Trans i18nKey="account:profilePictureHeading" />
          </span>
          <span className="text-muted-foreground text-xs">
            <Trans i18nKey="account:profilePictureUrlSubheading" />
          </span>
        </div>
      </div>
      <UpdateAccountImageFormContainer user={user} ownerUserId={ownerUserId} />
    </div>
  );
}