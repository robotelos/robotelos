// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0
// Sorting and filtering of the tables on the architecture pages. The tables are complete without it.
(function () {
  "use strict";
  var text = function (cell) { return cell ? cell.textContent.trim() : ""; };
  // On a phone the navigation scrolls, so show the active entry.
  var active = document.querySelector(".arc-nav a.is-active");
  if (active) active.parentNode.scrollLeft = active.offsetLeft - active.parentNode.clientWidth / 3;
  document.querySelectorAll(".arc-table").forEach(function (box) {
    var body = box.querySelector("tbody");
    var rows = body ? Array.prototype.slice.call(body.rows) : [];
    // A row without an ID continues the row above it, so the order must stay.
    rows.forEach(function (row) {
      Array.prototype.forEach.call(row.cells, function (cell) {
        if (/^(\d{4}-\d\d-\d\d|ADR \d+)$/.test(text(cell))) cell.className = "is-short";
      });
    });
    if (rows.length < 5 || rows.some(function (row) { return !text(row.cells[0]); })) return;
    box.querySelectorAll("thead th").forEach(function (head, column) {
      var button = document.createElement("button");
      button.type = "button";
      button.className = "arc-sort";
      button.textContent = text(head);
      head.textContent = "";
      head.appendChild(button);
      button.addEventListener("click", function () {
        var down = head.getAttribute("aria-sort") === "ascending";
        box.querySelectorAll("th").forEach(function (other) { other.removeAttribute("aria-sort"); });
        head.setAttribute("aria-sort", down ? "descending" : "ascending");
        rows.sort(function (a, b) {
          var order = text(a.cells[column]).localeCompare(text(b.cells[column]), "en", { numeric: true });
          return down ? -order : order;
        });
        rows.forEach(function (row) { body.appendChild(row); });
      });
    });
    if (rows.length < 15) return;
    var bar = document.createElement("p");
    bar.className = "arc-filter";
    var input = document.createElement("input");
    input.type = "search";
    input.placeholder = "Filter this table";
    input.setAttribute("aria-label", "Filter this table");
    var count = document.createElement("span");
    count.setAttribute("role", "status");
    bar.appendChild(input);
    bar.appendChild(count);
    box.parentNode.insertBefore(bar, box);
    input.addEventListener("input", function () {
      var words = input.value.toLowerCase().split(/\s+/).filter(Boolean);
      var shown = 0;
      rows.forEach(function (row) {
        var content = row.textContent.toLowerCase();
        row.hidden = !words.every(function (word) { return content.indexOf(word) >= 0; });
        if (!row.hidden) shown++;
      });
      count.textContent = words.length ? shown + " of " + rows.length : "";
    });
  });
})();
