(function () {
  function animOn() {
    var r = window.matchMedia && window.matchMedia("(prefers-reduced-motion: reduce)").matches;
    if (r) return false;
    return document.documentElement.getAttribute("data-anim") !== "off";
  }

  function isAdmin() {
    return document.body && document.body.getAttribute("data-admin") === "true";
  }

  var toastStack = null;
  function showToast(msg) {
    if (!msg) return;
    if (!toastStack) {
      toastStack = document.createElement("div");
      toastStack.className = "sc-toast-stack mono";
      toastStack.setAttribute("role", "status");
      document.body.appendChild(toastStack);
    }
    var item = document.createElement("div");
    item.className = "sc-toast";
    item.textContent = msg;
    toastStack.appendChild(item);
    while (toastStack.children.length > 4) {
      toastStack.removeChild(toastStack.firstChild);
    }
    setTimeout(function () {
      if (item.parentNode) item.parentNode.removeChild(item);
    }, 2200);
  }

  function tr(key, fallback) {
    return (window.SimpleCMSI18n && window.SimpleCMSI18n[key]) || fallback;
  }

  function setAnimState(enabled, persist, silent) {
    var val = enabled ? "on" : "off";
    document.documentElement.setAttribute("data-anim", val);
    if (persist) {
      try { localStorage.setItem("simplecms_anim", val); } catch (e) {}
    }
    var btn = document.getElementById("anim-toggle");
    if (btn) {
      var lblOn = btn.getAttribute("data-label-on") || tr("hud.anim_on", "[ANIM: ON]");
      var lblOff = btn.getAttribute("data-label-off") || tr("hud.anim_off", "[ANIM: OFF]");
      btn.textContent = enabled ? lblOn : lblOff;
      btn.setAttribute("aria-pressed", enabled ? "true" : "false");
    }
    if (!silent) showToast(enabled ? tr("js.anim_enabled", "Animations enabled") : tr("js.anim_disabled", "Animations disabled"));
  }

  function decryptText(el) {
    var orig = el.textContent;
    if (!orig || orig.length > 48) return;
    var glyphs = "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789/_#";
    var frame = 0;
    var total = 8;
    var timer = setInterval(function () {
      if (!animOn() || frame >= total) {
        clearInterval(timer);
        el.textContent = orig;
        return;
      }
      var pct = frame / total;
      var cut = Math.floor(orig.length * pct);
      var out = orig.slice(0, cut);
      for (var i = cut; i < orig.length; i++) {
        var ch = orig[i];
        out += (ch === " " || ch === "/") ? ch : glyphs[(i + frame * 5) % glyphs.length];
      }
      el.textContent = out;
      frame++;
    }, 28);
  }

  function animateNumericChange(el) {
    if (!animOn()) return;
    var targetText = el.textContent || "";
    var match = targetText.match(/^(\d+(?:\.\d+)?)(.*)$/);
    if (!match) return;
    var end = parseFloat(match[1]);
    var suffix = match[2] || "";
    var prev = parseFloat(el.getAttribute("data-prev-val"));
    el.setAttribute("data-prev-val", String(end));
    if (isNaN(prev) || prev === end) return;
    var dec = match[1].indexOf(".") >= 0 ? 1 : 0;
    var startTs = performance.now();
    var dur = 320;
    if (el._scRaf) cancelAnimationFrame(el._scRaf);
    function step(now) {
      var t = Math.min(1, (now - startTs) / dur);
      var val = prev + (end - prev) * t;
      el._scUpdating = true;
      el.textContent = val.toFixed(dec) + suffix;
      el._scUpdating = false;
      if (t < 1 && animOn()) {
        el._scRaf = requestAnimationFrame(step);
      } else {
        el._scRaf = 0;
        el._scUpdating = true;
        el.textContent = targetText;
        el._scUpdating = false;
      }
    }
    el._scRaf = requestAnimationFrame(step);
  }

  function initTopologyForce() {
    var svg = document.querySelector(".topology-svg");
    if (!svg) return;
    var circles = svg.querySelectorAll("circle");
    var lines = svg.querySelectorAll("line");
    var texts = svg.querySelectorAll("text");
    if (circles.length < 2 || lines.length < 1) return;

    var nodes = [];
    for (var i = 0; i < lines.length && i + 1 < circles.length; i++) {
      var c = circles[i + 1];
      var lbl = texts[i + 1] || null;
      var bx = parseFloat(c.getAttribute("cx")) || 320;
      var by = parseFloat(c.getAttribute("cy")) || 105;
      nodes.push({ c: c, line: lines[i], lbl: lbl, bx: bx, by: by, phase: i * 1.4 });
    }
    if (nodes.length === 0) return;

    var lastTick = 0;
    var topoRaf = 0;
    var inView = true;
    function canRun() {
      return svg.isConnected && inView && !document.hidden && animOn();
    }
    function schedule() {
      if (!topoRaf && canRun()) topoRaf = requestAnimationFrame(tick);
    }
    function tick(now) {
      topoRaf = 0;
      if (!canRun()) return;
      if (now - lastTick >= 33) {
        lastTick = now;
        var t = now * 0.0012;
        for (var j = 0; j < nodes.length; j++) {
          var n = nodes[j];
          var x = n.bx + Math.sin(t + n.phase) * 4.5;
          var y = n.by + Math.cos(t * 1.15 + n.phase) * 3.5;
          n.c.setAttribute("cx", x.toFixed(1));
          n.c.setAttribute("cy", y.toFixed(1));
          n.line.setAttribute("x2", x.toFixed(1));
          n.line.setAttribute("y2", y.toFixed(1));
          if (n.lbl) {
            n.lbl.setAttribute("x", x.toFixed(1));
            n.lbl.setAttribute("y", (y + 20).toFixed(1));
          }
        }
      }
      topoRaf = requestAnimationFrame(tick);
    }
    document.addEventListener("visibilitychange", schedule);
    var animBtn = document.getElementById("anim-toggle");
    if (animBtn) animBtn.addEventListener("click", function () { setTimeout(schedule, 0); });
    if (typeof IntersectionObserver !== "undefined") {
      var io = new IntersectionObserver(function (es) {
        inView = !es.length || es[0].isIntersecting;
        schedule();
      });
      io.observe(svg);
    }
    schedule();
  }

  document.addEventListener("DOMContentLoaded", function () {
    // Sync HUD toggle button
    setAnimState(document.documentElement.getAttribute("data-anim") !== "off", false, true);
    var toggle = document.getElementById("anim-toggle");
    if (toggle) {
      toggle.addEventListener("click", function () {
        var next = document.documentElement.getAttribute("data-anim") === "off";
        setAnimState(next, true, false);
      });
    }

    // Boot indicator once per session on public pages
    if (animOn() && !isAdmin()) {
      try {
        if (sessionStorage.getItem("simplecms_booted") !== "1") {
          sessionStorage.setItem("simplecms_booted", "1");
          var boot = document.createElement("div");
          boot.className = "sc-boot-bar mono";
          boot.textContent = tr("js.boot_ok", "INITIALIZING NODE… OK");
          boot.addEventListener("click", function () {
            if (boot.parentNode) boot.parentNode.removeChild(boot);
          });
          document.body.appendChild(boot);
          setTimeout(function () {
            if (boot.parentNode) boot.parentNode.removeChild(boot);
          }, 980);
        }
      } catch (e) {}

      // Brief title decrypt on public headers
      document.querySelectorAll(".window-title, [data-decrypt]").forEach(decryptText);
    }

    // Theme glitch & toast on theme selector change
    var sel = document.getElementById("theme-switcher");
    var glitchTimer = 0;
    if (sel) {
      sel.addEventListener("change", function () {
        if (animOn() && !isAdmin()) {
          document.body.classList.remove("sc-theme-glitch");
          if (glitchTimer) clearTimeout(glitchTimer);
          requestAnimationFrame(function () {
            requestAnimationFrame(function () {
              document.body.classList.add("sc-theme-glitch");
              glitchTimer = setTimeout(function () { document.body.classList.remove("sc-theme-glitch"); }, 240);
            });
          });
        }
        showToast(tr("js.theme_toast", "Theme: {name}").replace("{name}", sel.value));
      });
    }

    // Button & pill pointer ripple
    document.addEventListener("click", function (ev) {
      if (!animOn()) return;
      var btn = ev.target && ev.target.closest ? ev.target.closest(".btn, .nav-pill") : null;
      if (!btn) return;
      var rect = btn.getBoundingClientRect();
      var r = document.createElement("span");
      r.className = "sc-ripple";
      r.style.left = (ev.clientX - rect.left) + "px";
      r.style.top = (ev.clientY - rect.top) + "px";
      btn.appendChild(r);
      setTimeout(function () {
        if (r.parentNode) r.parentNode.removeChild(r);
      }, 450);
    });

    // Smooth numeric updates on SSE telemetry nodes
    ["hud-uptime", "hud-ram", "hud-readers"].forEach(function (id) {
      var el = document.getElementById(id);
      if (!el || typeof MutationObserver === "undefined") return;
      el.setAttribute("data-prev-val", parseFloat(el.textContent) || "0");
      var mo = new MutationObserver(function () {
        if (!el._scUpdating) animateNumericChange(el);
      });
      mo.observe(el, { childList: true, characterData: true, subtree: true });
    });

    // HTMX HUD activity indicator
    var dot = document.querySelector(".hud-dot");
    if (dot) {
      document.body.addEventListener("htmx:beforeRequest", function () { dot.classList.add("is-busy"); });
      document.body.addEventListener("htmx:afterRequest", function () { dot.classList.remove("is-busy"); });
    }

    initTopologyForce();
  });

  function handleVT(ev) {
    if (!ev.viewTransition) return;
    if (ev.viewTransition.ready) ev.viewTransition.ready.catch(function () {});
    if (ev.viewTransition.updateCallbackDone) ev.viewTransition.updateCallbackDone.catch(function () {});
    if (ev.viewTransition.finished) ev.viewTransition.finished.catch(function () {});
    if (!animOn() || isAdmin() || document.hidden) {
      try { ev.viewTransition.skipTransition(); } catch (e) {}
    }
  }
  window.addEventListener("pageswap", handleVT);
  window.addEventListener("pagereveal", handleVT);

  window.SimpleCMSAnim = {
    toast: showToast,
    setEnabled: function (v) { setAnimState(!!v, true, false); }
  };
})();
