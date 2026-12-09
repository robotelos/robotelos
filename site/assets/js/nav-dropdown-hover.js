// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0
/** Sync aria-expanded / .show on desktop hover (CSS opens the menu). */
(function () {
  var mq = window.matchMedia("(hover: hover) and (min-width: 992px)");

  function setOpen(drop, open) {
    var toggle = drop.querySelector('[data-bs-toggle="dropdown"]');
    if (!toggle) return;
    toggle.setAttribute("aria-expanded", open ? "true" : "false");
    toggle.classList.toggle("show", open);
  }

  function bindDrop(drop) {
    if (drop.dataset.hoverBound === "1") return;
    drop.dataset.hoverBound = "1";

    drop.addEventListener("mouseenter", function () {
      setOpen(drop, true);
    });
    drop.addEventListener("mouseleave", function () {
      setOpen(drop, false);
    });
    drop.addEventListener("focusin", function () {
      setOpen(drop, true);
    });
    drop.addEventListener("focusout", function (ev) {
      if (!drop.contains(ev.relatedTarget)) setOpen(drop, false);
    });
  }

  function bind() {
    if (!mq.matches) return;
    document.querySelectorAll(".robotelos-navbar .nav-item.dropdown").forEach(bindDrop);
  }

  function bindMenu() {
    var nav = document.querySelector(".robotelos-navbar");
    var toggle = nav && nav.querySelector("[data-nav-toggle]");
    if (!toggle) return;

    function setMenu(open) {
      nav.classList.toggle("is-open", open);
      toggle.setAttribute("aria-expanded", open ? "true" : "false");
    }

    toggle.addEventListener("click", function () {
      setMenu(!nav.classList.contains("is-open"));
    });
    document.addEventListener("keydown", function (ev) {
      if (ev.key === "Escape" && nav.classList.contains("is-open")) {
        setMenu(false);
        toggle.focus();
      }
    });
    // Small screens: group names expand and collapse their pages (accordion).
    var narrow = window.matchMedia("(max-width: 991.98px)");
    var groups = Array.prototype.slice.call(nav.querySelectorAll(".robotelos-navbar__dropdown"));
    function expand(group, open) {
      group.classList.toggle("is-expanded", open);
      var t = group.querySelector(".dropdown-toggle");
      if (t) t.setAttribute("aria-expanded", open ? "true" : "false");
    }
    groups.forEach(function (group) {
      var t = group.querySelector(".dropdown-toggle");
      if (!t) return;
      // Capture phase: keep Bootstrap's dropdown from also reacting.
      t.addEventListener("click", function (ev) {
        if (!narrow.matches) return;
        ev.preventDefault();
        ev.stopImmediatePropagation();
        var open = !group.classList.contains("is-expanded");
        groups.forEach(function (g) { expand(g, false); });
        expand(group, open);
      }, true);
    });
    // Open the group of the current section when the menu opens.
    toggle.addEventListener("click", function () {
      if (!narrow.matches || !nav.classList.contains("is-open")) return;
      var active = nav.querySelector(".robotelos-navbar__dropdown .robotelos-nav-link.active");
      groups.forEach(function (g) { expand(g, !!active && g.contains(active)); });
    });

    nav.querySelectorAll(".robotelos-dropdown__item, .robotelos-navbar__mobile-only a").forEach(function (a) {
      a.addEventListener("click", function () { setMenu(false); });
    });
  }

  // Language switcher: a button that opens a small list; closes on outside click, Escape, or choosing a language.
  function bindLang() {
    document.querySelectorAll("[data-lang-switch]").forEach(function (box) {
      var btn = box.querySelector(".lang-switch__btn"), menu = box.querySelector(".lang-switch__menu");
      if (!btn || !menu) return;
      function set(open) { menu.hidden = !open; btn.setAttribute("aria-expanded", open ? "true" : "false"); }
      btn.addEventListener("click", function (ev) { ev.stopPropagation(); set(menu.hidden); });
      document.addEventListener("click", function (ev) { if (!box.contains(ev.target)) set(false); });
      box.addEventListener("keydown", function (ev) { if (ev.key === "Escape") { set(false); btn.focus(); } });
    });
  }

  function init() {
    bind();
    bindMenu();
    bindLang();
  }

  if (document.readyState === "loading") {
    document.addEventListener("DOMContentLoaded", init);
  } else {
    init();
  }
  mq.addEventListener("change", bind);
})();