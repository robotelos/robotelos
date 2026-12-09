// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0
// Remembers the reader's language and, on a page that exists only in English (docs, blog), says so in that language.
// A page that has translations is a deliberate choice of the reader, so it only updates the remembered language.
(function () {
  var KEY = "robotelos-lang";
  var get = function () { try { return localStorage.getItem(KEY); } catch (e) { return null; } };
  var set = function (v) { try { localStorage.setItem(KEY, v); } catch (e) {} };
  var lang = (document.documentElement.lang || "en").split("-")[0];
  var translated = !!document.querySelector('link[rel="alternate"][hreflang]');   // the page exists in more than one language
  // Choosing a language in the switcher is an explicit choice.
  document.querySelectorAll(".lang-switch__menu a").forEach(function (a) {
    a.addEventListener("click", function () { set(a.getAttribute("hreflang") || "en"); });
  });
  if (translated) { set(lang); return; }
  var want = get();
  if (!want || want === "en" || lang !== "en") return;
  var el = document.getElementById("lang-notice-data");
  if (!el) return;
  var d;
  try { d = JSON.parse(el.textContent)[want]; } catch (e) { return; }
  if (!d) return;
  var bar = document.createElement("div");
  bar.className = "lang-notice";
  bar.setAttribute("role", "note");
  bar.lang = want;
  var p = document.createElement("p");
  p.textContent = d.text + " ";
  var a = document.createElement("a");
  // Only a path on this site: a data value must never become a javascript: or foreign URL.
  a.href = window.location.origin + (/^\/[A-Za-z0-9_\-\/]*$/.test(d.home) ? encodeURI(d.home) : "/"); a.textContent = d.link + " →";
  p.appendChild(a);
  var x = document.createElement("button");
  x.type = "button"; x.className = "lang-notice__close"; x.setAttribute("aria-label", d.close); x.textContent = "×";
  x.addEventListener("click", function () { bar.remove(); });
  bar.append(p, x);
  var header = document.querySelector(".robotelos-header");
  if (header && header.parentNode) header.parentNode.insertBefore(bar, header.nextSibling); else document.body.prepend(bar);
})();
