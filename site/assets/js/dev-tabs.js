// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0
/** Tabbed code samples ([data-dev-tabs]): switch panels and update the source label. */
(function () {
  document.querySelectorAll("[data-dev-tabs]").forEach(function (root) {
    var source = root.querySelector("[data-dev-source]");
    root.querySelectorAll(".dev-tabs__label").forEach(function (btn) {
      btn.addEventListener("click", function () {
        var id = btn.getAttribute("data-dev-tab");
        root.querySelectorAll(".dev-tabs__label").forEach(function (b) {
          var on = b === btn;
          b.classList.toggle("is-active", on);
          b.setAttribute("aria-selected", on ? "true" : "false");
        });
        root.querySelectorAll("[data-dev-panel]").forEach(function (p) {
          p.classList.toggle("is-hidden", p.getAttribute("data-dev-panel") !== id);
        });
        if (source && btn.dataset.devSourceLabel) source.textContent = btn.dataset.devSourceLabel;
      });
    });
  });
})();
