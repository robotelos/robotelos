// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0
// Draws the Mermaid diagrams of a page. If one fails, its source text stays readable.
(function () {
  if (!window.mermaid) return;
  var dark = document.documentElement.getAttribute("data-bs-theme") === "dark";
  window.mermaid.initialize({
    startOnLoad: false,
    securityLevel: "strict",
    theme: dark ? "dark" : "neutral",
    fontFamily: getComputedStyle(document.body).fontFamily,
  });
  window.mermaid.run({ querySelector: "pre.mermaid", suppressErrors: true });
})();
