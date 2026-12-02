// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Texts are written in English where they are used, and the English text is the key, as on the Deployments screens. A language
// other than English is a dictionary from that text to its translation; a text with no entry shows in English.

export type Locale = "en" | "de";

const de: Record<string, string> = {
  "Agent Playground": "Agent Playground",
  "Talk to one of your agents. Only agents that are deployed are offered.": "Sprechen Sie mit einem Ihrer Agenten. Angeboten werden nur Agenten, die deployt sind.",
  "Agent": "Agent",
  "New conversation": "Neue Unterhaltung",
  "Conversations": "Unterhaltungen",
  "No conversations yet. Start one with an agent.": "Noch keine Unterhaltungen. Starten Sie eine mit einem Agenten.",
  "No agent is deployed, so there is nobody to talk to. Deploy an agent first.": "Es ist kein Agent deployt, mit dem Sie sprechen könnten. Deployen Sie zuerst einen Agenten.",
  "The agents come from the setting NEXT_PUBLIC_ROBOTELOS_PLAYGROUND_AGENTS, not from the deployments.": "Die Agenten stammen aus der Einstellung NEXT_PUBLIC_ROBOTELOS_PLAYGROUND_AGENTS, nicht aus den Deployments.",
  "Write a message": "Nachricht schreiben",
  "Send": "Senden",
  "Show widgets": "Widgets anzeigen",
  "Off: the agent's questions arrive as plain text and you answer by writing.": "Aus: Die Fragen des Agenten kommen als Text und Sie antworten schriftlich.",
  "Connected": "Verbunden",
  "Connecting": "Verbindung wird aufgebaut",
  "Reconnecting": "Verbindung wird wiederhergestellt",
  "Closed": "Getrennt",
  "You": "Sie",
  "Answered: {option}": "Beantwortet: {option}",
  "That question was answered already.": "Diese Frage wurde schon beantwortet.",
  "The message was not sent: {reason}": "Die Nachricht wurde nicht gesendet: {reason}",
  "The conversation could not be opened: {reason}": "Die Unterhaltung konnte nicht geöffnet werden: {reason}",
  "Open this conversation again after the connection is back.": "Öffnen Sie die Unterhaltung erneut, sobald die Verbindung wieder steht.",
  "Choose a conversation or start a new one.": "Wählen Sie eine Unterhaltung oder starten Sie eine neue.",
  "Reading the agents": "Die Agenten werden gelesen",
  "The agents could not be read: {reason}": "Die Agenten konnten nicht gelesen werden: {reason}",
};

let current: Locale = "en";

export function setLocale(locale: Locale): void {
  current = locale;
}

export function t(text: string, params?: Record<string, string | number>): string {
  const phrase = (current === "de" ? de[text] : undefined) ?? text;
  return params ? phrase.replace(/\{(\w+)\}/g, (whole, name: string) => (name in params ? String(params[name]) : whole)) : phrase;
}

export const germanTexts = de;
