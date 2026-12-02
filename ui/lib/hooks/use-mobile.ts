// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { useEffect, useState } from 'react';

/** Viewports narrower than this many pixels count as mobile. */
const MOBILE_MAX_EXCLUSIVE = 768;

/** True on narrow viewports; false until the first client-side measurement. */
export function useIsMobile(): boolean {
  const [narrow, setNarrow] = useState<boolean | undefined>(undefined);

  useEffect(() => {
    const query = window.matchMedia(`(max-width: ${MOBILE_MAX_EXCLUSIVE - 1}px)`);
    const measure = () => setNarrow(window.innerWidth < MOBILE_MAX_EXCLUSIVE);

    query.addEventListener('change', measure);
    measure();

    return () => query.removeEventListener('change', measure);
  }, []);

  return narrow === true;
}
