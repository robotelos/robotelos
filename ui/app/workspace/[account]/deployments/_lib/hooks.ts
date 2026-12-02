'use client';

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { useCallback, useEffect, useRef, useState } from "react";
import { ApiError } from "./api";
import { t } from "./i18n";

export type Live<T> = {
  data: T | null;
  /** The error of the latest read; the data of the read before stays on screen. */
  error: ApiError | Error | null;
  /** When the data was read, as an instant in milliseconds; 0 before the first read. */
  readAt: number;
  refreshing: boolean;
  refresh: () => void;
};

/** How old a reading may be before the return of the tab or the focus of the window reads again. */
export const STALE_AFTER_MS = 10_000;

/**
 * useLive reads with load when the screen opens, when the tab becomes visible or the window gets the focus (if the reading
 * is older than STALE_AFTER_MS), and when refresh is called. While moving(data, now) says that something is still changing
 * and the tab is visible it also reads every intervalMs; at rest there is no timer. The last good reading stays on screen.
 */
export function useLive<T>(load: (signal: AbortSignal) => Promise<T>, deps: unknown[], intervalMs: number, moving: (data: T, now: number) => boolean): Live<T> {
  const [data, setData] = useState<T | null>(null);
  const [error, setError] = useState<Live<T>["error"]>(null);
  const [readAt, setReadAt] = useState(0);
  const [refreshing, setRefreshing] = useState(false);
  const loadRef = useRef(load);
  loadRef.current = load;
  const [tick, setTick] = useState(0);
  // Only the first read and one the person asked for count as work in progress; the refresh that runs by itself does not
  // flip the button every few seconds.
  const hasData = useRef(false);
  const manual = useRef(false);

  useEffect(() => {
    const controller = new AbortController();
    if (!hasData.current || manual.current) setRefreshing(true);
    manual.current = false;
    loadRef.current(controller.signal).then((value) => {
      if (controller.signal.aborted) return;
      hasData.current = true;
      setData(value);
      setError(null);
      setReadAt(Date.now());
    }).catch((e: unknown) => {
      if (controller.signal.aborted) return;
      setError(e instanceof Error ? e : new Error(t("The read failed")));
    }).finally(() => { if (!controller.signal.aborted) setRefreshing(false); });
    return () => controller.abort();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [...deps, tick]);

  // Whether the reading, as it was taken, shows something that still changes. Judged once per reading, at the instant of it.
  const [inMotion, setInMotion] = useState(false);
  const movingRef = useRef(moving);
  movingRef.current = moving;
  useEffect(() => {
    setInMotion(data !== null && movingRef.current(data, readAt || Date.now()));
  }, [data, readAt]);

  const [visible, setVisible] = useState(true);
  const readAtRef = useRef(0);
  readAtRef.current = readAt;
  useEffect(() => {
    const check = () => {
      const shown = document.visibilityState !== "hidden";
      setVisible(shown);
      if (shown && readAtRef.current > 0 && Date.now() - readAtRef.current > STALE_AFTER_MS) setTick((n) => n + 1);
    };
    check();
    document.addEventListener("visibilitychange", check);
    window.addEventListener("focus", check);
    return () => { document.removeEventListener("visibilitychange", check); window.removeEventListener("focus", check); };
  }, []);

  useEffect(() => {
    if (!inMotion || !visible) return;
    const id = window.setInterval(() => setTick((n) => n + 1), intervalMs);
    return () => window.clearInterval(id);
  }, [inMotion, visible, intervalMs]);

  const refresh = useCallback(() => { manual.current = true; setTick((n) => n + 1); }, []);
  return { data, error, readAt, refreshing, refresh };
}

/** useNow is the current instant, renewed every intervalMs, for countdowns and "updated x ago". */
export function useNow(intervalMs: number): number {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    const id = window.setInterval(() => setNow(Date.now()), intervalMs);
    return () => window.clearInterval(id);
  }, [intervalMs]);
  return now;
}
