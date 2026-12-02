// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { notFound } from "next/navigation";

import type { ComponentType } from "react";

import { isPlatformAdmin } from "../_lib/server/admin-status";

/**
 * Wraps a page or layout so that only platform administrators can reach it.
 * Everybody else gets the not-found page, which hides that the route exists.
 */
export function AdminGuard<Props extends object>(Inner: ComponentType<Props>) {
  async function Guarded(props: Props) {
    const allowed = await isPlatformAdmin();
    if (!allowed) {
      notFound();
    }
    return <Inner {...props} />;
  }

  return Guarded;
}
