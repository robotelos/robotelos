// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0
// Homepage scroll behavior: the expanding "Why Robotelos exists" film and the platform activity detail.
// Everything here is progressive enhancement; without it the page reads top to bottom.
(function () {
  "use strict";
  var reduce = window.matchMedia && window.matchMedia("(prefers-reduced-motion: reduce)").matches;

  // 1. Scroll-expanding video. The section is tall; the stage is sticky; progress drives --p.
  var band = document.querySelector("[data-why-video]");
  if (band && !reduce) {
    band.classList.add("is-scrolly");
    var ticking = false;
    var update = function () {
      ticking = false;
      var r = band.getBoundingClientRect();
      var travel = r.height - window.innerHeight;
      var p = travel > 0 ? Math.min(1, Math.max(0, -r.top / (travel * 0.55))) : 1;
      band.style.setProperty("--p", p.toFixed(3));
    };
    window.addEventListener("scroll", function () {
      if (!ticking) { ticking = true; requestAnimationFrame(update); }
    }, { passive: true });
    window.addEventListener("resize", update);
    update();
  }
  if (band) {
    var video = band.querySelector("video");
    var play = band.querySelector(".why-video__play");
    var poster = band.querySelector(".why-video__poster");
    var time = band.querySelector("[data-time]");
    if (video && play) {
      play.addEventListener("click", function () { poster.hidden = true; video.controls = true; video.play(); });
      video.addEventListener("timeupdate", function () {
        var s = Math.floor(video.currentTime);
        time.textContent = Math.floor(s / 60) + ":" + String(s % 60).padStart(2, "0");
      });
    }
  }

  // 2. Platform activities: a tab widget (role=tablist) over the steps rail.
  //    Click or arrow keys choose a step. A progress bar walks through the four once while the section
  //    is in view; any interaction ends the walk and leaves control to the reader.
  var section = document.getElementById("platform");
  var wrap = section && section.querySelector("[data-activity-detail]");
  var list = section && section.querySelector(".steps");
  var steps = list ? Array.prototype.slice.call(list.querySelectorAll(".steps__step")) : [];
  var panels = wrap ? Array.prototype.slice.call(wrap.querySelectorAll("[data-activity]")) : [];
  if (wrap && steps.length && steps.length === panels.length) {
    section.classList.add("is-tabbed");
    wrap.classList.add("is-tabbed");
    list.setAttribute("role", "tablist");
    var bar = document.createElement("div");
    bar.className = "activity-progress";
    bar.setAttribute("aria-hidden", "true");
    bar.innerHTML = "<i></i>";
    wrap.insertBefore(bar, wrap.firstChild);
    var fill = bar.firstChild;
    var current = 0;
    var manual = reduce;   // reduced motion: never auto-advance
    var show = function (i, focus) {
      current = i;
      steps.forEach(function (s, k) {
        var on = k === i;
        s.classList.toggle("steps__step--focal", on);
        s.classList.toggle("is-selected", on);
        s.setAttribute("aria-selected", on ? "true" : "false");
        s.tabIndex = on ? 0 : -1;
      });
      panels.forEach(function (p, k) { p.classList.toggle("is-active", k === i); p.setAttribute("aria-hidden", k === i ? "false" : "true"); });
      if (focus) steps[i].focus();
      restart();
    };
    var restart = function () {   // retrigger the CSS fill animation from zero
      fill.style.animation = "none";
      void fill.offsetWidth;
      fill.style.animation = "";
    };
    steps.forEach(function (s, i) {
      s.id = s.id || "activity-tab-" + i;
      s.setAttribute("role", "tab");
      s.setAttribute("aria-controls", panels[i].id);
      panels[i].setAttribute("role", "tabpanel");
      panels[i].setAttribute("aria-labelledby", s.id);
      s.addEventListener("click", function (e) {
        if (e.target.closest("a")) return;
        stop(); show(i);
      });
      s.addEventListener("keydown", function (e) {
        var n = steps.length, t = null;
        if (e.key === "ArrowRight" || e.key === "ArrowDown") t = (i + 1) % n;
        else if (e.key === "ArrowLeft" || e.key === "ArrowUp") t = (i + n - 1) % n;
        else if (e.key === "Home") t = 0;
        else if (e.key === "End") t = n - 1;
        else if (e.key === "Enter" || e.key === " ") t = i;
        if (t === null) return;
        e.preventDefault(); stop(); show(t, true);
      });
    });
    var stop = function () { manual = true; wrap.classList.add("is-manual"); wrap.classList.remove("is-playing"); };
    // advance when the fill animation ends
    fill.addEventListener("animationend", function () {
      if (manual) return;
      if (current < steps.length - 1) show(current + 1);
      else stop();                       // one pass only
    });
    // pause while the pointer or focus is inside the widget
    var pause = function (v) { wrap.classList.toggle("is-paused", v); section.classList.toggle("is-paused", v); };
    [wrap, list].forEach(function (el) {
      el.addEventListener("mouseenter", function () { pause(true); });
      el.addEventListener("mouseleave", function () { pause(false); });
    });
    show(0);
    if (manual) { wrap.classList.add("is-manual"); }
    else if ("IntersectionObserver" in window) {
      new IntersectionObserver(function (es) {
        wrap.classList.toggle("is-playing", es[0].isIntersecting && !manual);
      }, { threshold: 0.6 }).observe(wrap);
    } else { stop(); }
  }

  // 3. "Start anywhere" story: step through the evening one moment at a time.
  //    Past steps stay readable, future steps fade, the goal-status chip follows the current step.
  //    One automatic pass while in view; any control ends it. Without JS the board is static.
  var story = document.querySelector("[data-story]");
  var sPlayer = story && story.querySelector("[data-story-player]");
  var sSteps = story ? Array.prototype.slice.call(story.querySelectorAll(".story__step")) : [];
  if (sPlayer && sSteps.length) {
    sPlayer.hidden = false;
    story.classList.add("is-interactive");
    var chip = story.querySelector("[data-story-state]"), nEl = story.querySelector("[data-story-n]");
    var bBar = story.querySelector("[data-story-bar]"), whereEl = story.querySelector("[data-story-where]");
    var bPrev = story.querySelector("[data-story-prev]"), bNext = story.querySelector("[data-story-next]"), bPlay = story.querySelector("[data-story-play]");
    var firstRender = true, cur = 0, playing = false, timer = null, STEP_MS = 3400, done = false;
    // Device stage: each step has a prepared screen (a voice call, the app with its task list, a lock screen).
    // The stage puts the current one into the current device frame.
    var stage = story.querySelector("[data-story-stage]");
    var stageUpdate = function () {};
    if (stage) {
      stage.hidden = false;
      story.classList.add("has-stage");
      var snaps = Array.prototype.slice.call(stage.querySelectorAll(".snap"));
      var devBox = stage.querySelector("[data-stage-device]");
      var frames = { phone: devBox.querySelector(".dev--phone"), laptop: devBox.querySelector(".dev--laptop"), pocket: devBox.querySelector(".dev--pocket") };
      var q = function (sel) { return stage.querySelector(sel); };
      var dots = Array.prototype.slice.call(stage.querySelectorAll(".stage__dot"));
      var flipTimer = null;
      dots.forEach(function (d) { d.addEventListener("click", function () { go(+d.dataset.go); setPlay(false); }); });
      stageUpdate = function () {
        var st = sSteps[cur], dev = st.dataset.device || "phone", offline = st.dataset.offline === "true";
        devBox.dataset.stageDevice = dev;
        devBox.classList.toggle("is-offline", offline);
        Object.keys(frames).forEach(function (k) { frames[k].hidden = k !== dev; });
        var where = st.dataset.where || "";
        stage.querySelectorAll("[data-dev-where]").forEach(function (e) { e.textContent = where; });
        var snap = snaps[cur];
        var screen = frames[dev].querySelector("[data-dev-screen]");
        var notif = frames.pocket.querySelector("[data-dev-notif]");
        clearTimeout(flipTimer);
        if (dev === "pocket") {
          var n = snap.querySelector(".snap__notif");
          notif.textContent = n ? n.textContent : ""; notif.hidden = !n;
        } else if (screen) {
          var copy = snap.cloneNode(true);
          copy.removeAttribute("data-step");
          screen.replaceChildren(copy);
          // Human approval: the card waits for the tap, then the task and the card switch to Approved.
          var card = copy.querySelector("[data-approval]");
          if (card) {
            var flip = function () {
              card.classList.add("is-approved");
              var tag = copy.querySelector("[data-flip]");
              if (tag) { tag.textContent = tag.dataset.flip; tag.className = "tag tag--ok"; }
            };
            if (reduce) flip(); else flipTimer = setTimeout(flip, 1600);
          }
          screen.scrollTop = screen.scrollHeight;
        }
        var you = st.querySelector(".story__you"), rt = st.querySelector(".story__robotelos");
        q("[data-stage-where]").textContent = where;
        q("[data-stage-title]").textContent = you.querySelector("h3").textContent;
        q("[data-stage-text]").textContent = you.querySelector("p:not(.story__where)").textContent;
        q("[data-stage-rt-title]").textContent = rt.querySelector("h3").textContent.replace(/^Robotelos:\s*/, "");
        q("[data-stage-rt-text]").textContent = rt.querySelector("p").textContent;
        var rtBox = q("[data-stage-rt]");
        rtBox.className = "stage__rt" + (rt.classList.contains("story__robotelos--alert") ? " is-alert" : rt.classList.contains("story__robotelos--done") ? " is-done" : "");
        dots.forEach(function (d, k) { d.classList.toggle("is-current", k === cur); d.classList.toggle("is-past", k < cur); if (k === cur) d.setAttribute("aria-current", "step"); else d.removeAttribute("aria-current"); });
      };
    }
    var render = function () {
      sSteps.forEach(function (st, k) {
        st.classList.toggle("is-current", k === cur);
        st.classList.toggle("is-past", k < cur);
        st.classList.toggle("is-future", k > cur);
        if (k === cur) st.setAttribute("aria-current", "step"); else st.removeAttribute("aria-current");
      });
      var st = sSteps[cur];
      chip.textContent = st.dataset.state;
      chip.dataset.tone = st.dataset.tone || "";
      if (whereEl) whereEl.textContent = st.dataset.where || "";
      nEl.textContent = cur + 1;
      stageUpdate();
      bBar.style.width = ((cur + 1) / sSteps.length * 100) + "%";
      bPrev.disabled = cur === 0;
      bNext.disabled = cur === sSteps.length - 1;
      // In the stacked (narrow) layout the current step can sit off screen; bring it into view.
      if (!stage && window.matchMedia("(max-width: 1020px)").matches && !firstRender) {
        var r = st.getBoundingClientRect();
        if (r.top < 120 || r.bottom > window.innerHeight - 20) {
          st.scrollIntoView({ block: "center", behavior: reduce ? "auto" : "smooth" });
        }
      }
      firstRender = false;
    };
    var setPlay = function (on) {
      playing = on; clearTimeout(timer);
      bPlay.textContent = on ? "❚❚" : (cur === sSteps.length - 1 ? "↺" : "▶");
      bPlay.setAttribute("aria-label", on ? "Pause" : (cur === sSteps.length - 1 ? "Replay" : "Play"));
      if (on) timer = setTimeout(tick, STEP_MS);
    };
    var tick = function () {
      if (cur < sSteps.length - 1) { cur++; render(); }
      if (cur >= sSteps.length - 1) { setPlay(false); } else { setPlay(true); }
    };
    var go = function (i) { cur = Math.max(0, Math.min(sSteps.length - 1, i)); render(); };
    bPrev.addEventListener("click", function () { go(cur - 1); setPlay(false); });
    bNext.addEventListener("click", function () { go(cur + 1); setPlay(false); });
    bPlay.addEventListener("click", function () {
      if (playing) { setPlay(false); return; }
      if (cur === sSteps.length - 1) go(0);
      setPlay(true);
    });
    sSteps.forEach(function (st, i) { st.addEventListener("click", function (e) { if (!e.target.closest("a,button")) { go(i); setPlay(false); } }); });
    story.addEventListener("keydown", function (e) {
      if (e.key === "ArrowRight") { go(cur + 1); setPlay(false); e.preventDefault(); }
      else if (e.key === "ArrowLeft") { go(cur - 1); setPlay(false); e.preventDefault(); }
    });
    // Pause only while the pointer is on the controls, so content scrolling under a still cursor never stalls the walk.
    sPlayer.addEventListener("mouseenter", function () { if (playing) { clearTimeout(timer); } });
    sPlayer.addEventListener("mouseleave", function () { if (playing) { timer = setTimeout(tick, STEP_MS); } });
    render(); setPlay(false);
    if (reduce) { /* no autoplay; reader steps through */ }
    else if ("IntersectionObserver" in window) {
      var sio = new IntersectionObserver(function (es) {
        if (es[0].isIntersecting && !done) { done = true; sio.disconnect(); setPlay(true); }
      }, { rootMargin: "-30% 0px -30% 0px", threshold: 0 });   // starts once the story crosses the middle of the screen
      sio.observe(story);
    }
  }
  // 4. "Agents that pursue goals": the three layers as tabs, each drawn with the dinner goal.
  //    One automatic pass while in view; any interaction ends it. Without JS all three panels show.
  var lay = document.querySelector("[data-layers]");
  var lvWrap = document.querySelector("[data-layers-viz]");
  var lTabs = lay ? Array.prototype.slice.call(lay.querySelectorAll(".layer")) : [];
  var lPanels = lvWrap ? Array.prototype.slice.call(lvWrap.querySelectorAll("[data-layer-panel]")) : [];
  if (lay && lvWrap && lTabs.length && lTabs.length === lPanels.length) {
    lay.classList.add("is-tabbed"); lvWrap.classList.add("is-tabbed");
    lay.setAttribute("role", "tablist"); lay.setAttribute("aria-label", "The three layers");
    var lCur = 0, lManual = reduce, lTimer = null, lStarted = false, LMS = 5200;
    var lShow = function (i, focus) {
      lCur = i;
      lTabs.forEach(function (t, k) {
        t.classList.toggle("is-selected", k === i);
        t.setAttribute("aria-selected", k === i ? "true" : "false");
        t.tabIndex = k === i ? 0 : -1;
      });
      lPanels.forEach(function (p, k) { p.classList.toggle("is-active", k === i); p.setAttribute("aria-hidden", k === i ? "false" : "true"); });
      if (focus) lTabs[i].focus();
    };
    var lStop = function () { lManual = true; clearTimeout(lTimer); };
    var lTick = function () {
      if (lManual) return;
      if (lCur < lTabs.length - 1) { lShow(lCur + 1); lTimer = setTimeout(lTick, LMS); }
    };
    lTabs.forEach(function (t, i) {
      t.setAttribute("role", "tab");
      t.setAttribute("aria-controls", lPanels[i].id);
      lPanels[i].setAttribute("role", "tabpanel");
      lPanels[i].setAttribute("aria-labelledby", t.id);
      t.addEventListener("click", function () { lStop(); lShow(i); });
      t.addEventListener("keydown", function (e) {
        var n = lTabs.length, x = null;
        if (e.key === "ArrowRight" || e.key === "ArrowDown") x = (i + 1) % n;
        else if (e.key === "ArrowLeft" || e.key === "ArrowUp") x = (i + n - 1) % n;
        else if (e.key === "Home") x = 0;
        else if (e.key === "End") x = n - 1;
        else if (e.key === "Enter" || e.key === " ") x = i;
        if (x === null) return;
        e.preventDefault(); lStop(); lShow(x, true);
      });
    });
    lShow(0);
    if (!lManual && "IntersectionObserver" in window) {
      var lio = new IntersectionObserver(function (es) {
        if (es[0].isIntersecting && !lStarted) { lStarted = true; lio.disconnect(); lTimer = setTimeout(lTick, LMS); }
      }, { rootMargin: "-25% 0px -25% 0px", threshold: 0 });
      lio.observe(lvWrap);
    }
  }
})();
