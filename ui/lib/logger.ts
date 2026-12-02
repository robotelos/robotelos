// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import pino, { type DestinationStream, type Logger } from 'pino';

/**
 * A pino logger as the web application wants it: JSON lines, the level by its name, and an `Error`
 * passed as `error` written with its message and stack (pino does that only for `err` by itself).
 * `level` defaults to the `LOG_LEVEL` of the environment, then to `info`. The destination is for
 * tests; without one pino writes to the standard output, or to the console in a browser.
 */
export function createLogger(options: { level?: string; destination?: DestinationStream } = {}): Logger {
  const settings = {
    level: options.level ?? process.env.LOG_LEVEL ?? 'info',
    formatters: { level: (label: string) => ({ level: label }) },
    serializers: { error: pino.stdSerializers.err },
  };
  return options.destination ? pino(settings, options.destination) : pino(settings);
}

let shared: Logger | undefined;

/** The logger of the process. Made on first use, so importing this module does nothing by itself. */
export function getLogger(): Logger {
  shared ??= createLogger();
  return shared;
}
