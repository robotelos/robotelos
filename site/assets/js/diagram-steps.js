// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0
// Docs diagrams: show the tip of the hovered or focused box under the figure, and step through the boxes.
(function () {
  document.querySelectorAll("figure.dg-figure").forEach(function (fig) {
    var nodes = Array.prototype.slice.call(fig.querySelectorAll(".dg-node"));
    if (nodes.length < 2) return;
    var tip = document.createElement("p");
    tip.className = "dg-tip";
    tip.setAttribute("aria-live", "polite");
    var bar = document.createElement("div");
    bar.className = "dg-bar";
    var count = document.createElement("span");
    count.className = "dg-count";
    function btn(t, label) {
      var b = document.createElement("button");
      b.type = "button"; b.textContent = t; b.setAttribute("aria-label", label);
      return b;
    }
    var prev = btn("Back", "Previous step"), next = btn("Next", "Next step");
    bar.append(prev, next, count);
    var cap = fig.querySelector("figcaption");
    (cap || fig.lastElementChild).insertAdjacentElement("afterend", tip);
    tip.insertAdjacentElement("afterend", bar);
    var cur = -1;
    function show(i, focus) {
      nodes.forEach(function (n) { n.classList.remove("is-on"); });
      cur = i;
      if (i < 0) { tip.textContent = ""; count.textContent = ""; return; }
      var n = nodes[i];
      n.classList.add("is-on");
      var title = n.querySelector("text:not([font-family*=mono])");
      tip.textContent = (title ? title.textContent + ": " : "") + (n.getAttribute("data-tip") || "");
      count.textContent = (i + 1) + " of " + nodes.length;
      if (focus) n.focus({ preventScroll: true });
    }
    function go(d) { show((cur + d + nodes.length) % nodes.length, false); }
    prev.addEventListener("click", function () { go(-1); });
    next.addEventListener("click", function () { go(1); });
    nodes.forEach(function (n, i) {
      n.addEventListener("mouseenter", function () { show(i, false); });
      n.addEventListener("focus", function () { show(i, false); });
      n.addEventListener("click", function () { show(i, false); });
    });
    fig.addEventListener("mouseleave", function () { if (document.activeElement && fig.contains(document.activeElement)) return; show(-1); });
    fig.addEventListener("keydown", function (e) {
      if (e.key === "ArrowRight" || e.key === "ArrowDown") { e.preventDefault(); go(1); nodes[cur].focus({ preventScroll: true }); }
      if (e.key === "ArrowLeft" || e.key === "ArrowUp") { e.preventDefault(); go(-1); nodes[cur].focus({ preventScroll: true }); }
    });
  });
})();
