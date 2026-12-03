// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

/**
 * The auth strategy that goes with a provider the user just picked. Ollama has no
 * credential (`none`); every other provider leaves `none` behind for `api_key`, so a
 * model edited from ollama to openai does not keep a strategy the API would refuse.
 */
export function authStrategyForProvider(provider: string, current: string): string {
  if (provider === 'ollama') return 'none';
  return current === 'none' ? 'api_key' : current;
}
