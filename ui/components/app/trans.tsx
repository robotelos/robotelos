// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

'use client';

import { Trans as I18nextTrans } from 'react-i18next';

// The translated text for a key, in the language of the nearest I18nextProvider. The props are those of
// react-i18next's Trans; this module is the one place the app imports it from.
export function Trans(props: React.ComponentProps<typeof I18nextTrans>) {
  // Trans escapes values itself; unescape once so React is the only layer that escapes them.
  return <I18nextTrans shouldUnescape {...props} />;
}
