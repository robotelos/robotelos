// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0
/** Keeps sticky in-page nav below the measured site header (no overlap). */
(function () {
  var root = document.documentElement;

  function measure() {
    var header = document.querySelector(".robotelos-header");
    var h = 0;
    if (header) {
      h = Math.ceil(header.getBoundingClientRect().height);
    } else {
      var bar = document.querySelector(".robotelos-navbar.td-navbar");
      if (bar) h = Math.ceil(bar.getBoundingClientRect().height);
    }
    if (h > 0) {
      root.style.setProperty("--robotelos-header-height", h + "px");
    }

    var jumpMax = 0;
    document.querySelectorAll(".home-jump").forEach(function (jump) {
      jumpMax = Math.max(jumpMax, jump.offsetHeight);
    });
    root.style.setProperty("--robotelos-jump-height", jumpMax + "px");
  }

  function scheduleMeasure() {
    window.requestAnimationFrame(measure);
  }

  if (document.fonts && document.fonts.ready) {
    document.fonts.ready.then(scheduleMeasure).catch(scheduleMeasure);
  } else {
    scheduleMeasure();
  }
  window.addEventListener("load", scheduleMeasure, { passive: true });
  window.addEventListener("resize", scheduleMeasure, { passive: true });

  if (typeof ResizeObserver !== "undefined") {
    var headerEl = document.querySelector(".robotelos-header");
    if (headerEl) {
      new ResizeObserver(scheduleMeasure).observe(headerEl);
    }
    document.querySelectorAll(".home-jump").forEach(function (jump) {
      new ResizeObserver(scheduleMeasure).observe(jump);
    });
  }
})();