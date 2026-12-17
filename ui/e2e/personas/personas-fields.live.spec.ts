// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { type Page, expect, test } from "@playwright/test";

import { controlApi, unique } from "../support/stack";
import { fullSpec, personasApi } from "./support/personas-api";
import { PersonaFormObject } from "./support/personas.po";

// The persona form shows every field of PersonaSpec: what is entered, kept and cleared is verified through the API.
test.describe.configure({ timeout: 150_000 });

let accountId: string;

test.beforeEach(async ({ page, baseURL }) => {
  accountId = await controlApi(page.request, baseURL!).freshProject("personas");
});

const api = (page: Page, baseURL: string | undefined) => personasApi(page.request, baseURL!);

test("create stores every field entered", async ({ page, baseURL }) => {
  const form = new PersonaFormObject(page);
  const name = `all-${unique()}`;
  await form.openNew(accountId);
  await form.choose("persona-scope-select", "Personal");
  await form.choose("persona-language-select", "German");
  await form.choose("persona-tone-select", "Polite");
  await form.choose("persona-knowledge-select", "Beginner");
  await form.choose("persona-emotional-select", "Impatient");
  await form.fill("persona-name-input", name);
  await form.fill("persona-description-input", "Entered by hand");
  await form.fill("persona-tts-voice-input", "voice-b");
  await form.fill("persona-spoken-language-input", "de-AT");
  await form.fill("persona-speech-style-input", "hesitant");
  await form.fill("persona-speech-pause-input", "400");
  await form.fill("persona-speech-rate-input", "0.25");
  await page.getByTestId("persona-behavior-interruptions").click();
  await form.addEntry("persona-behavior-modifiers", "asks twice");
  await form.addEntry("persona-traits", "patient");
  await form.addEntry("persona-traits", "shy");
  await form.addEntry("persona-fillers", "well");
  await form.addEntry("persona-self-corrections", "no, sorry");
  await form.create();

  expect(await api(page, baseURL).byName(accountId, name)).toMatchObject({
    name,
    description: "Entered by hand",
    scope: "personal",
    language: "German",
    tone: "Polite",
    knowledgeLevel: "Beginner",
    emotionalState: "Impatient",
    behaviorModifiers: ["interruptions", "asks twice"],
    ttsVoice: "voice-b",
    spokenLanguage: "de-AT",
    traits: ["patient", "shy"],
    speech: { style: "hesitant", fillers: ["well"], selfCorrections: ["no, sorry"], pauseMs: 400, rate: 0.25 },
  });
});

test("changing only the name changes nothing else", async ({ page, baseURL }) => {
  const personas = api(page, baseURL);
  // Blank entries stored by another client (the server accepts them) are part of the persona too.
  const spec = fullSpec(`keep-${unique()}`);
  const blanks = {
    behaviorModifiers: ["typos", "", "talks in circles"],
    traits: ["curious", " ", "terse"],
    speech: { ...spec.speech, fillers: ["um", "", "you know"], selfCorrections: ["", "I mean", ""] },
  };
  const seeded = await personas.create(accountId, { ...spec, ...blanks });
  const before = await personas.get(accountId, seeded.id);
  expect(before).toMatchObject(blanks);
  const form = new PersonaFormObject(page);
  await form.openEdit(accountId, seeded.id);
  await expect(page.getByTestId("persona-traits-input")).toHaveCount(3);
  await expect(page.getByTestId("persona-speech-rate-input")).toHaveValue("0.5");
  const name = `kept-${unique()}`;
  await form.fill("persona-name-input", name);
  // A row added and left blank is not stored.
  await page.getByTestId("persona-traits-add").click();
  await form.save();

  const after = await personas.get(accountId, seeded.id);
  expect(after).toEqual({ ...before, name, version: before.version + 1, updatedAt: after.updatedAt });
});

test("German with nothing specified is stored as such, on create and on edit", async ({ page, baseURL }) => {
  const personas = api(page, baseURL);
  const unspecified = (p: { tone?: string; knowledgeLevel?: string; emotionalState?: string }) =>
    [p.tone, p.knowledgeLevel, p.emotionalState].map((value) => value ?? "");
  const form = new PersonaFormObject(page);
  const name = `german-${unique()}`;
  await form.openNew(accountId);
  await expect(page.getByTestId("persona-tone-select")).toContainText("Unspecified");
  await form.choose("persona-language-select", "German");
  await form.fill("persona-name-input", name);
  await form.create();
  const created = await personas.byName(accountId, name);
  expect(created.language).toBe("German");
  expect(unspecified(created)).toEqual(["", "", ""]);

  const seeded = await personas.create(accountId, fullSpec(`unset-${unique()}`));
  await form.openEdit(accountId, seeded.id);
  await form.choose("persona-language-select", "German");
  await form.choose("persona-tone-select", "Unspecified");
  await form.choose("persona-knowledge-select", "Unspecified");
  await form.choose("persona-emotional-select", "Unspecified");
  await form.save();
  const after = await personas.get(accountId, seeded.id);
  expect(after.language).toBe("German");
  expect(unspecified(after)).toEqual(["", "", ""]);
});

test("clearing a field clears it", async ({ page, baseURL }) => {
  const personas = api(page, baseURL);
  const seeded = await personas.create(accountId, fullSpec(`clear-${unique()}`));
  const form = new PersonaFormObject(page);
  await form.openEdit(accountId, seeded.id);
  for (const field of ["description", "tts-voice", "spoken-language", "speech-style", "speech-pause", "speech-rate"]) {
    await form.fill(`persona-${field}-input`, "");
  }
  for (const list of ["persona-behavior-modifiers", "persona-traits", "persona-fillers", "persona-self-corrections"]) {
    await form.removeEntries(list);
  }
  await form.save();

  const after = await personas.get(accountId, seeded.id);
  expect([after.description, after.ttsVoice, after.spokenLanguage].map((value) => value ?? "")).toEqual(["", "", ""]);
  expect(after.behaviorModifiers ?? []).toEqual([]);
  expect(after.traits ?? []).toEqual([]);
  expect(after.speech ?? null).toBeNull();
  expect(after.tone).toBe("Direct");
});

test("the scope cannot be changed on edit, and saving another field keeps it", async ({ page, baseURL }) => {
  const personas = api(page, baseURL);
  for (const scope of ["team", "personal"]) {
    const seeded = await personas.create(accountId, { ...fullSpec(`scope-${scope}-${unique()}`), scope });
    const form = new PersonaFormObject(page);
    await form.openEdit(accountId, seeded.id);
    await expect(page.getByTestId("persona-scope-select")).toBeDisabled();
    await expect(page.getByTestId("persona-scope-select")).toContainText(scope === "team" ? "Team" : "Personal");
    await expect(page.getByText("The scope is set when the persona is created. To move it, delete it and create it again.")).toBeVisible();
    await form.fill("persona-description-input", "Saved with the scope locked");
    await form.save();
    const after = await personas.get(accountId, seeded.id);
    expect(after).toMatchObject({ scope, description: "Saved with the scope locked", version: seeded.version + 1 });
  }
});

test("a taken name shows the server's message and creates nothing", async ({ page, baseURL }) => {
  const personas = api(page, baseURL);
  const name = `caller-${unique()}`;
  await personas.create(accountId, fullSpec(name));
  const form = new PersonaFormObject(page);
  await form.openNew(accountId);
  await form.fill("persona-name-input", name);
  await page.getByTestId("persona-form-submit").click({ timeout: 15_000 });
  await expect(page.getByText("a persona with that name or identity already exists").first()).toBeVisible({ timeout: 30_000 });
  expect(await personas.countNamed(accountId, name)).toBe(1);
});
