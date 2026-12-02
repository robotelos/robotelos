// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import clsx, { type ClassValue } from 'clsx';
import { twMerge } from 'tailwind-merge';

/**
 * Joins class names, skipping falsy values, and lets a later Tailwind utility
 * override a conflicting earlier one.
 */
export function cn(...classes: ClassValue[]): string {
  return twMerge(clsx(classes));
}
