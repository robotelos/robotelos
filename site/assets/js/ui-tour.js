// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0
// Console tour: one screenshot at a time with a highlighted area and a caption. Screenshots only.
(function () {
  document.querySelectorAll("[data-ui-tour]").forEach(function (root) {
    var steps = Array.prototype.slice.call(root.querySelectorAll(".ui-tour__step"));
    if (!steps.length) return;
    var W = +root.dataset.w, H = +root.dataset.h, cur = 0;
    root.classList.add("is-live");
    root.setAttribute("role", "group");
    root.setAttribute("aria-label", "Console tour");
    steps.forEach(function (s) {
      var b = s.dataset.box.split(",").map(Number);
      var hl = document.createElement("span");
      hl.className = "ui-tour__hl";
      hl.style.cssText = "left:" + (b[0] / W * 100) + "%;top:" + (b[1] / H * 100) + "%;width:" + (b[2] / W * 100) + "%;height:" + (b[3] / H * 100) + "%";
      s.querySelector(".ui-tour__shot").appendChild(hl);
    });
    var bar = document.createElement("div");
    bar.className = "ui-tour__bar";
    var prev = document.createElement("button"), next = document.createElement("button"), pos = document.createElement("span");
    prev.type = next.type = "button";
    prev.textContent = "Back"; next.textContent = "Next";
    pos.className = "ui-tour__pos"; pos.setAttribute("aria-live", "polite");
    var dots = document.createElement("span");
    dots.className = "ui-tour__dots";
    steps.forEach(function (_, i) {
      var d = document.createElement("button");
      d.type = "button"; d.setAttribute("aria-label", "Go to step " + (i + 1));
      d.addEventListener("click", function () { show(i); });
      dots.appendChild(d);
    });
    bar.append(prev, next, dots, pos);
    root.appendChild(bar);
    function show(i) {
      cur = (i + steps.length) % steps.length;
      steps.forEach(function (s, k) { s.hidden = k !== cur; });
      Array.prototype.forEach.call(dots.children, function (d, k) { d.classList.toggle("is-on", k === cur); });
      pos.textContent = "Step " + (cur + 1) + " of " + steps.length;
    }
    prev.addEventListener("click", function () { show(cur - 1); });
    next.addEventListener("click", function () { show(cur + 1); });
    root.tabIndex = 0;
    root.addEventListener("keydown", function (e) {
      if (e.key === "ArrowRight" || e.key === "ArrowLeft") e.stopPropagation();
      if (e.key === "ArrowRight") { e.preventDefault(); show(cur + 1); }
      if (e.key === "ArrowLeft") { e.preventDefault(); show(cur - 1); }
    });
    show(0);
  });
})();
