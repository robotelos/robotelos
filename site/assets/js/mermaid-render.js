// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0
// Draws the Mermaid diagrams of a page. If one fails, its source text stays readable.
(function () {
  "use strict";
  if (!window.mermaid) return;
  var dark = document.documentElement.getAttribute("data-bs-theme") === "dark";
  window.mermaid.initialize({
    startOnLoad: false,
    securityLevel: "strict",
    theme: dark ? "dark" : "neutral",
    fontFamily: getComputedStyle(document.body).fontFamily,
  });

  // A node ends with the ID of its page. Where the page links that ID, the node links it too.
  function linkNodes(diagram) {
    var routes = {};
    document.querySelectorAll(".arc-content a[href]").forEach(function (link) {
      if (/^[A-Z]+-\d+$/.test(link.textContent)) routes[link.textContent] = link.getAttribute("href");
    });
    diagram.querySelectorAll("g.node").forEach(function (node) {
      var id = (node.textContent.match(/[A-Z]+-\d+\s*$/) || [""])[0].trim();
      if (!routes[id]) return;
      var link = document.createElementNS("http://www.w3.org/2000/svg", "a");
      link.setAttribute("href", routes[id]);
      node.parentNode.insertBefore(link, node);
      link.appendChild(node);
    });
  }

  // The width of a diagram is its real size, so a wide one scrolls and stays readable.
  function keepReadable(diagram) {
    var svg = diagram.querySelector("svg");
    var width = svg && svg.viewBox.baseVal && svg.viewBox.baseVal.width;
    if (!width) return;
    svg.style.width = Math.round(width) + "px";
    svg.style.maxWidth = "none";
    if (width > diagram.clientWidth) {
      svg.style.width = Math.round(Math.max(diagram.clientWidth, width * 0.5)) + "px";
      diagram.tabIndex = 0;
    }
  }

  window.mermaid.run({ querySelector: "pre.mermaid", suppressErrors: true }).then(function () {
    document.querySelectorAll("pre.mermaid").forEach(function (diagram) {
      keepReadable(diagram);
      linkNodes(diagram);
    });
  });
})();
