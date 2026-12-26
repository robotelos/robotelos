// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import test from "node:test";
import assert from "node:assert/strict";
import { inferBasePath, stripBasePath } from "./base-path.mjs";

test("infers an empty mount path for root-hosted Hugo output", () => {
  assert.equal(inferBasePath('<link rel=canonical href=https://docs.example.test/>'), "");
  assert.equal(stripBasePath("/docs/page/", ""), "/docs/page/");
});

test("maps Pages URLs back under the public directory", () => {
  const basePath = inferBasePath('<link rel=canonical href=https://example.github.io/robotelos/>');
  assert.equal(basePath, "/robotelos");
  assert.equal(stripBasePath("/robotelos/docs/page/", basePath), "/docs/page/");
  assert.equal(stripBasePath("/robotelos/", basePath), "/");
  assert.equal(stripBasePath("/docs/page/", basePath), "/docs/page/");
  assert.equal(stripBasePath("/robotelos-other/page/", basePath), "/robotelos-other/page/");
});

test("parses canonical link attributes regardless of order or quoting", () => {
  assert.equal(inferBasePath('<link href="https://example.test/mounted/" rel="canonical">'), "/mounted");
});

test("falls back safely when the canonical root URL is unavailable", () => {
  assert.equal(inferBasePath("<html><head></head></html>"), "");
  assert.equal(inferBasePath('<link rel=canonical href="not a URL">'), "");
});
