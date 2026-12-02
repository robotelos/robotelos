// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { describe, expect, it } from "vitest";

import { germanTexts, setLocale, t } from "./i18n";

describe("t", () => {
  it("says the English text, and the German one when the language is German", () => {
    setLocale("en");
    expect(t("Send")).toBe("Send");
    setLocale("de");
    expect(t("Send")).toBe("Senden");
    expect(t("A text with no entry")).toBe("A text with no entry");
    setLocale("en");
  });

  it("fills placeholders and leaves an unknown one as it is", () => {
    setLocale("de");
    expect(t("Answered: {option}", { option: "Kaffee" })).toBe("Beantwortet: Kaffee");
    expect(t("{a} and {b}", { a: "x" })).toBe("x and {b}");
    setLocale("en");
  });

  it("keeps the placeholders of every German entry the same as its English text", () => {
    const names = (s: string) => [...s.matchAll(/\{(\w+)\}/g)].map((m) => m[1]).sort().join(",");
    for (const [en, de] of Object.entries(germanTexts)) expect(names(de), en).toBe(names(en));
  });
});
