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
    nav.querySelectorAll(".robotelos-dropdown__item, .robotelos-navbar__mobile-only a").forEach(function (a) {
      a.addEventListener("click", function () { setMenu(false); });
    });
  }

  function init() {
    bind();
    bindMenu();
  }

  if (document.readyState === "loading") {
    document.addEventListener("DOMContentLoaded", init);
  } else {
    init();
  }
  mq.addEventListener("change", bind);
})();