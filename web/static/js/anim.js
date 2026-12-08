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
    setTimeout(function () {
      if (item.parentNode) item.parentNode.removeChild(item);
    }, 2200);
  }

  function setAnimState(enabled, persist, silent) {
    var val = enabled ? "on" : "off";
    document.documentElement.setAttribute("data-anim", val);
    if (persist) {
      try { localStorage.setItem("simplecms_anim", val); } catch (e) {}
    }
    var btn = document.getElementById("anim-toggle");
    if (btn) {
      btn.textContent = enabled ? "[ANIM: ON]" : "[ANIM: OFF]";
      btn.setAttribute("aria-pressed", enabled ? "true" : "false");
    }
    if (!silent) showToast(enabled ? "Animations enabled" : "Animations disabled");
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
    function step(now) {
      var t = Math.min(1, (now - startTs) / dur);
      var val = prev + (end - prev) * t;
      el._scUpdating = true;
      el.textContent = val.toFixed(dec) + suffix;
      el._scUpdating = false;
      if (t < 1 && animOn()) {
        requestAnimationFrame(step);
      } else {
        el._scUpdating = true;
        el.textContent = targetText;
        el._scUpdating = false;
      }
    }
    requestAnimationFrame(step);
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
    function tick(now) {
      if (!document.hidden && animOn()) {
        if (now - lastTick >= 33) { // ~30 FPS cap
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
      }
      requestAnimationFrame(tick);
    }
    requestAnimationFrame(tick);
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
          boot.textContent = "INITIALIZING NODE… OK";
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
    if (sel) {
      sel.addEventListener("change", function () {
        if (animOn() && !isAdmin()) {
          document.body.classList.remove("sc-theme-glitch");
          void document.body.offsetWidth;
          document.body.classList.add("sc-theme-glitch");
          setTimeout(function () { document.body.classList.remove("sc-theme-glitch"); }, 240);
        }
        showToast("Theme: " + sel.value);
      });
    }

    // Desktop-only PCB parallax
    var pcb = document.querySelector(".pcb-bg svg");
    var desktopFine = window.matchMedia && window.matchMedia("(pointer: fine) and (min-width: 900px)").matches;
    if (pcb && desktopFine && !isAdmin()) {
      window.addEventListener("mousemove", function (ev) {
        if (!animOn() || document.hidden) return;
        var dx = ((ev.clientX / window.innerWidth) - 0.5) * -14;
        var dy = ((ev.clientY / window.innerHeight) - 0.5) * -10;
        pcb.style.transform = "translate3d(" + dx.toFixed(1) + "px," + dy.toFixed(1) + "px,0)";
      }, { passive: true });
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
