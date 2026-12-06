// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0
// Console tour: controls above, one step at a time. Screenshots zoom to the highlighted area. No backend.
(function () {
  var reduce = window.matchMedia && window.matchMedia("(prefers-reduced-motion: reduce)").matches;
  document.querySelectorAll("[data-ui-tour]").forEach(function (root) {
    var steps = Array.prototype.slice.call(root.querySelectorAll(".ui-tour__step"));
    if (!steps.length) return;
    var W = +root.dataset.w, H = +root.dataset.h, cur = 0, zoomOn = true;
    var endUrl = root.dataset.endUrl, endLabel = root.dataset.endLabel || "Start building";
    root.classList.add("is-live");
    if (reduce) root.classList.add("is-still");
    root.setAttribute("role", "group");
    root.setAttribute("aria-label", "Console tour");

    steps.forEach(function (s) {
      if (!s.dataset.box) return;
      var b = s.dataset.box.split(",").map(Number);
      var fx = b[0] / W, fy = b[1] / H, fw = b[2] / W, fh = b[3] / H;
      s._f = { x: fx, y: fy, w: fw, h: fh };
      var hl = document.createElement("span");
      hl.className = "ui-tour__hl";
      hl.style.cssText = "left:" + fx * 100 + "%;top:" + fy * 100 + "%;width:" + fw * 100 + "%;height:" + fh * 100 + "%";
      s.querySelector(".ui-tour__zoom").appendChild(hl);
    });

    var bar = document.createElement("div");
    bar.className = "ui-tour__bar";
    function mk(tag, text, label) {
      var e = document.createElement(tag);
      if (tag === "button") e.type = "button";
      e.textContent = text;
      if (label) e.setAttribute("aria-label", label);
      return e;
    }
    var prev = mk("button", "Back", "Previous step"), next = mk("button", "Next", "Next step");
    var zoom = mk("button", "Whole screen", "Show the whole screen");
    zoom.className = "ui-tour__zoombtn";
    var pos = mk("span", ""); pos.className = "ui-tour__pos"; pos.setAttribute("aria-live", "polite");
    var dots = document.createElement("span"); dots.className = "ui-tour__dots";
    steps.forEach(function (s, i) {
      var d = mk("button", "", "Step " + (i + 1) + ": " + s.dataset.title);
      d.title = s.dataset.title;
      d.addEventListener("click", function () { show(i); });
      dots.appendChild(d);
    });
    bar.append(prev, next, dots, zoom, pos);
    root.insertBefore(bar, root.firstChild);

    function clamp(v, lo, hi) { return Math.max(lo, Math.min(hi, v)); }
    function applyZoom(step) {
      var z = step.querySelector(".ui-tour__zoom");
      if (!z) return;
      var f = step._f;
      if (!f || !zoomOn) { z.style.transform = ""; return; }
      var s = Math.max(1, Math.min(2.4, 0.7 / f.w, 0.7 / f.h));
      var cx = f.x + f.w / 2, cy = f.y + f.h / 2;
      var tx = clamp(0.5 - cx * s, 1 - s, 0), ty = clamp(0.5 - cy * s, 1 - s, 0);
      z.style.transform = "translate(" + tx * 100 + "%," + ty * 100 + "%) scale(" + s + ")";
    }
    function show(i) {
      if (i < 0) i = 0;
      if (i >= steps.length) {
        if (endUrl) { window.location.href = endUrl; return; }
        i = 0;
      }
      cur = i;
      steps.forEach(function (s, k) { s.hidden = k !== cur; });
      applyZoom(steps[cur]);
      Array.prototype.forEach.call(dots.children, function (d, k) {
        d.classList.toggle("is-on", k === cur);
        d.classList.toggle("is-done", k < cur);
        if (k === cur) d.setAttribute("aria-current", "step"); else d.removeAttribute("aria-current");
      });
      pos.textContent = "Step " + (cur + 1) + " of " + steps.length;
      prev.disabled = cur === 0;
      var last = cur === steps.length - 1;
      next.textContent = last ? (endUrl ? endLabel : "Start over") : "Next";
      next.classList.toggle("is-final", last);
      zoom.hidden = !steps[cur]._f;
    }
    prev.addEventListener("click", function () { show(cur - 1); });
    next.addEventListener("click", function () { show(cur + 1); });
    zoom.addEventListener("click", function () {
      zoomOn = !zoomOn;
      zoom.textContent = zoomOn ? "Whole screen" : "Zoom in";
      zoom.setAttribute("aria-label", zoomOn ? "Show the whole screen" : "Zoom to the highlighted area");
      applyZoom(steps[cur]);
    });
    root.tabIndex = 0;
    root.addEventListener("keydown", function (e) {
      if (e.key === "ArrowRight" || e.key === "ArrowLeft") e.stopPropagation();
      if (e.key === "ArrowRight") { e.preventDefault(); show(cur + 1); }
      if (e.key === "ArrowLeft") { e.preventDefault(); show(cur - 1); }
    });
    show(0);
  });
})();
