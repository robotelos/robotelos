// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

(function () {
  document.querySelectorAll("[data-dev-tabs]").forEach(function (root) {
  var copyBtn = root.querySelector("[data-dev-copy]");
  if (!copyBtn) return;
  copyBtn.addEventListener("click", function () {
    var panel = root.querySelector("[data-dev-panel]:not(.is-hidden)");
    var code = panel && panel.querySelector("code");
    if (!code) return;
    var text = code.textContent;
    navigator.clipboard.writeText(text).then(
      function () {
        var prev = copyBtn.textContent;
        copyBtn.textContent = "Copied";
        setTimeout(function () {
          copyBtn.textContent = prev;
        }, 1600);
      },
      function () {
        copyBtn.textContent = "Copy failed";
      }
    );
  });
  });
})();