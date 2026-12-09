// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

(function () {
  const stackCopy = {
    console: {
      title: "Console on Control API",
      body: "Workspace settings and agent operations in the browser—every mutation goes through the same REST gateway as automation tools.",
    },
    cli: {
      title: "CLI on Control API",
      body: "Script deploys, members, and profiles with `robotelos`—parity-tested against the same RPC surface as MCP and the console.",
    },
    mcp: {
      title: "MCP on Control API",
      body: "IDE and agent hosts call account-scoped tools; no service-role shortcuts into the database.",
    },
    sdk: {
      title: "TypeScript SDK on Control API",
      body: "OpenAPI-generated client for portals and internal tools—typed errors map to gRPC semantics.",
    },
    protocol: {
      title: "Protocol clients on Gateway",
      body: "WebSocket, gRPC, or HTTP+SSE—conversations, cursor recovery, and approvals without owning run state in the client.",
    },
    control: {
      titleSuffix: "Control API",
      body: "Accounts, agents, releases, models, skills, MCP servers—versioned and authorized per membership.",
    },
    gateway: {
      titleSuffix: "Gateway",
      body: "RoboCoP delivery, session fan-out, and approval receipts—work continues when the client disconnects.",
    },
    engine: {
      titleSuffix: "Engine",
      body: "Runs, operations, and effect certainty—progression owned by the engine, not the transport.",
    },
    local: { meta: "Runtime: laptop or VM with Docker · ideal for quickstart" },
    postgres: { meta: "Runtime: PostgreSQL with RLS · robotelos_app role, integration-tested policies" },
    fleet: { meta: "Runtime: Kubernetes fleet adapters · placement and observed status" },
  };

  const pipelineCopy = {
    ask: {
      title: "Ask",
      body: "A person states a goal in any channel. Robotelos binds it to an account and conversation, not to one browser tab.",
    },
    plan: {
      title: "Plan",
      body: "The goal becomes ordered tasks with dependencies—visible steps, not a single opaque model reply.",
    },
    approve: {
      title: "Approve",
      body: "Before consequential effects, the exact payload is shown once. A yes applies only to those details and can expire.",
    },
    act: {
      title: "Act",
      body: "Each operation is recorded in the ledger. Retries fence stale attempts; ambiguous externals stay UNKNOWN.",
    },
    record: {
      title: "Record",
      body: "Confirmations and audit trail travel with the goal. Any client can resume the same durable view.",
    },
  };

  // Text from data/tour_js.yaml, rendered as JSON by layouts/partials/tour/page.html. The English above is the fallback.
  let T = null;
  try { T = JSON.parse(document.getElementById("tour-strings").textContent); } catch (e) {}
  if (T) {
    Object.keys(T.stack || {}).forEach((k) => { if (stackCopy[k]) stackCopy[k].body = T.stack[k]; });
    Object.keys(T.plane || {}).forEach((k) => { if (stackCopy[k]) stackCopy[k].titleSuffix = T.plane[k]; });
    Object.keys(T.runtime || {}).forEach((k) => { if (stackCopy[k]) stackCopy[k].meta = T.runtime[k]; });
    Object.keys(T.pipeline || {}).forEach((k) => { if (pipelineCopy[k]) pipelineCopy[k] = T.pipeline[k]; });
  }

  function initStack() {
    const widget = document.getElementById("tour-stack-widget");
    if (!widget) return;

    const titleEl = document.getElementById("tour-stack-title");
    const bodyEl = document.getElementById("tour-stack-body");
    const metaEl = document.getElementById("tour-stack-meta");
    const state = { surface: "console", plane: "control", runtime: "local" };

    function surfaceLabel(key) {
      return ((T && T.surface) || { console: "Console", cli: "CLI", mcp: "MCP", sdk: "TypeScript SDK", protocol: "Protocol" })[key] || key;
    }

    function render() {
      const surface = stackCopy[state.surface];
      const plane = stackCopy[state.plane];
      const runtime = stackCopy[state.runtime];
      const title =
        ((T && T.on) || "{surface} on {plane}").replace("{surface}", surfaceLabel(state.surface)).replace("{plane}", plane.titleSuffix);
      titleEl.textContent = title;
      bodyEl.textContent = surface.body;
      metaEl.textContent = runtime.meta;
    }

    widget.querySelectorAll(".tour-pill").forEach((btn) => {
      btn.addEventListener("click", () => {
        const group = btn.getAttribute("data-stack-group");
        const value = btn.getAttribute("data-stack-value");
        if (!group || !value) return;
        state[group] = value;
        widget.querySelectorAll(`.tour-pill[data-stack-group="${group}"]`).forEach((peer) => {
          const on = peer === btn;
          peer.classList.toggle("is-active", on);
          peer.setAttribute("aria-selected", on ? "true" : "false");
        });
        render();
      });
    });
    render();
  }

  function initPipeline() {
    const widget = document.getElementById("tour-pipeline-widget");
    if (!widget) return;
    const detail = document.getElementById("tour-pipeline-detail");

    widget.querySelectorAll("[data-pipeline-step]").forEach((btn) => {
      btn.addEventListener("click", () => {
        const step = btn.getAttribute("data-pipeline-step");
        const copy = pipelineCopy[step];
        if (!copy) return;
        widget.querySelectorAll(".tour-pipeline__step").forEach((peer) => {
          const on = peer === btn;
          peer.classList.toggle("is-active", on);
          peer.setAttribute("aria-selected", on ? "true" : "false");
        });
        const h = document.createElement("h3");
        h.textContent = copy.title;
        const p = document.createElement("p");
        p.textContent = copy.body;
        detail.replaceChildren(h, p);
      });
    });
  }

  const chapterIds = [
    "tour-control-plane",
    "tour-console",
    "tour-stack",
    "tour-pipeline",
    "tour-govern",
    "tour-start",
  ];

  let activeChapterIndex = 0;

  function setActiveChapter(index, opts) {
    const scroll = opts?.scroll !== false;
    if (index < 0 || index >= chapterIds.length) return;
    activeChapterIndex = index;
    const id = chapterIds[index];
    document.querySelectorAll(".tour-rail__link").forEach((link) => {
      link.classList.toggle("is-active", link.getAttribute("data-tour-chapter") === id);
    });
    const progress = document.getElementById("tour-progress");
    if (progress) progress.textContent = `${index + 1} / ${chapterIds.length}`;
    const prev = document.getElementById("tour-prev");
    const next = document.getElementById("tour-next");
    if (prev) prev.disabled = index === 0;
    if (next) {
      next.textContent = index === chapterIds.length - 1 ? "Finish" : "Next chapter";
    }
    if (scroll) {
      document.getElementById(id)?.scrollIntoView({ behavior: "smooth", block: "start" });
    }
  }

  function initChapterNav() {
    const links = document.querySelectorAll(".tour-rail__link");
    const chapters = document.querySelectorAll("[data-tour-chapter]");
    if (!links.length || !chapters.length) return;

    links.forEach((link) => {
      link.addEventListener("click", (e) => {
        const id = link.getAttribute("data-tour-chapter");
        const index = chapterIds.indexOf(id || "");
        if (index >= 0) {
          e.preventDefault();
          setActiveChapter(index);
        }
      });
    });

    document.getElementById("tour-prev")?.addEventListener("click", () => {
      setActiveChapter(activeChapterIndex - 1);
    });
    document.getElementById("tour-next")?.addEventListener("click", () => {
      if (activeChapterIndex >= chapterIds.length - 1) {
        document.getElementById("tour-start")?.scrollIntoView({ behavior: "smooth" });
        return;
      }
      setActiveChapter(activeChapterIndex + 1);
    });

    document.addEventListener("keydown", (e) => {
      if (e.target && ["INPUT", "TEXTAREA", "SELECT"].includes(e.target.tagName)) return;
      if (e.key === "ArrowRight" || e.key === "ArrowDown") {
        e.preventDefault();
        setActiveChapter(Math.min(activeChapterIndex + 1, chapterIds.length - 1));
      } else if (e.key === "ArrowLeft" || e.key === "ArrowUp") {
        e.preventDefault();
        setActiveChapter(Math.max(activeChapterIndex - 1, 0));
      }
    });

    const observer = new IntersectionObserver(
      (entries) => {
        entries.forEach((entry) => {
          if (!entry.isIntersecting) return;
          const id = entry.target.id;
          const index = chapterIds.indexOf(id);
          if (index >= 0) setActiveChapter(index, { scroll: false });
        });
      },
      { rootMargin: "-20% 0px -55% 0px", threshold: 0.02 },
    );

    chapters.forEach((section) => observer.observe(section));
    setActiveChapter(0, { scroll: false });
  }

  if (document.readyState === "loading") {
    document.addEventListener("DOMContentLoaded", () => {
      initStack();
      initPipeline();
      initChapterNav();
    });
  } else {
    initStack();
    initPipeline();
    initChapterNav();
  }
})();