'use client';

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { type ReactNode, use } from 'react';

import type { i18n } from 'i18next';
import { I18nextProvider } from 'react-i18next';

import type { I18nResolver, I18nSettings } from './index';
import { createLoadedInstance } from './load';

// One instance per language and list of namespaces, so the files are read once however often a tree renders.
const instances = new Map<string, Promise<i18n>>();

function instanceFor(settings: I18nSettings, resolver: I18nResolver): Promise<i18n> {
  const key = JSON.stringify([settings.lng, settings.fallbackLng, settings.ns]);
  let instance = instances.get(key);
  if (!instance) {
    instance = createLoadedInstance(settings, resolver);
    instances.set(key, instance);
  }
  return instance;
}

export function I18nProvider(props: { settings: I18nSettings; resolver: I18nResolver; children: ReactNode }) {
  const instance = use(instanceFor(props.settings, props.resolver));
  return <I18nextProvider i18n={instance}>{props.children}</I18nextProvider>;
}
