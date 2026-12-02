// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0
(function () {
  function cssPx(name, fallback) {
    var n = parseFloat(getComputedStyle(document.documentElement).getPropertyValue(name));
    return Number.isFinite(n) && n >= 0 ? n : fallback;
  }

  function anchorOffset() {
    return cssPx("--robotelos-header-height", 72) + cssPx("--robotelos-jump-height", 0) + 16;
  }

  function scrollToId(id, behavior) {
    var el = document.getElementById(id);
    if (!el) return;
    var y = el.getBoundingClientRect().top + window.scrollY - anchorOffset();
    window.scrollTo({ top: Math.max(0, y), behavior: behavior || "auto" });
  }

  // On narrow screens the bar scrolls sideways; keep the active link in view.
  function revealInBar(link) {
    var bar = link.parentElement;
    if (!bar || bar.scrollWidth <= bar.clientWidth) return;
    var left = link.offsetLeft;
    var right = left + link.offsetWidth;
    if (left < bar.scrollLeft || right > bar.scrollLeft + bar.clientWidth) {
      bar.scrollTo({ left: Math.max(0, left - 16), behavior: "smooth" });
    }
  }

  document.querySelectorAll(".home-jump").forEach(function (nav) {
    var links = Array.prototype.slice.call(nav.querySelectorAll(".home-jump__link[href^='#']"));
    if (!links.length) return;
    var sections = [];
    links.forEach(function (link) {
      var id = link.getAttribute("href").slice(1);
      var el = document.getElementById(id);
      if (el) sections.push(el);
      link.addEventListener("click", function (e) {
        e.preventDefault();
        scrollToId(id, "smooth");
        if (history.replaceState) {
          history.replaceState(null, "", "#" + id);
        } else {
          location.hash = id;
        }
      });
    });
    if (!sections.length) return;
    // The active section is the last one whose top has passed a line just below the sticky bars.
    var current = null;
    var pending = false;
    function update() {
      pending = false;
      var line = anchorOffset() + 24;
      var id = null;
      sections.forEach(function (s) {
        if (s.getBoundingClientRect().top <= line) id = s.id;
      });
      if (window.innerHeight + window.scrollY >= document.documentElement.scrollHeight - 2) {
        id = sections[sections.length - 1].id;
      }
      if (id === current) return;
      current = id;
      links.forEach(function (link) {
        var active = id !== null && link.getAttribute("href") === "#" + id;
        link.classList.toggle("is-active", active);
        if (active) revealInBar(link);
      });
    }
    function schedule() {
      if (pending) return;
      pending = true;
      window.requestAnimationFrame(update);
    }
    window.addEventListener("scroll", schedule, { passive: true });
    window.addEventListener("resize", schedule, { passive: true });
    schedule();
  });

  if (location.hash && location.hash.length > 1) {
    var hid = location.hash.slice(1);
    window.requestAnimationFrame(function () {
      scrollToId(hid, "auto");
    });
  }
})();