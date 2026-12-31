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
    if (!navigator.clipboard || !navigator.clipboard.writeText) {
      copyBtn.textContent = copyBtn.dataset.copyError || "Copy failed";
      return;
    }
    var originalLabel = copyBtn.dataset.copyLabel || copyBtn.textContent;
    copyBtn.dataset.copyLabel = originalLabel;
    navigator.clipboard.writeText(text).then(
      function () {
        copyBtn.textContent = copyBtn.dataset.copySuccess || "Copied";
        setTimeout(function () {
          copyBtn.textContent = originalLabel;
        }, 1600);
      },
      function () {
        copyBtn.textContent = copyBtn.dataset.copyError || "Copy failed";
      }
    );
  });
  });
})();