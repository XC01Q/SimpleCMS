(function () {
  var allowedThemes = ["gnome-dark", "blueprint-cyan", "gits-phosphor", "dedsec-crimson", "night-city"];

  function applyTheme(name, persist) {
    if (allowedThemes.indexOf(name) === -1) {
      return false;
    }
    document.documentElement.setAttribute("data-theme", name);
    if (persist !== false) {
      try {
        localStorage.setItem("simplecms_theme", name);
      } catch (e) {}
    }
    var select = document.getElementById("theme-switcher");
    if (select && select.value !== name) {
      select.value = name;
    }
    return true;
  }

  var i18nData = {};
  try {
    var rawI18n = document.getElementById("i18n-data");
    if (rawI18n && rawI18n.textContent) i18nData = JSON.parse(rawI18n.textContent);
  } catch (e) {}
  window.SimpleCMSI18n = i18nData;

  window.SimpleCMS = {
    setTheme: applyTheme
  };

  document.addEventListener("DOMContentLoaded", function () {
    // Sync language selector with URL/cookie endpoint
    var langSel = document.getElementById("lang-switcher");
    if (langSel) {
      langSel.addEventListener("change", function () {
        var next = langSel.getAttribute("data-next") || window.location.pathname || "/";
        window.location.href = "/lang/" + encodeURIComponent(langSel.value) + "?next=" + encodeURIComponent(next);
      });
    }

    // Sync theme selector with active theme
    var current = document.documentElement.getAttribute("data-theme") || "gnome-dark";
    var select = document.getElementById("theme-switcher");
    if (select) {
      select.value = current;
      select.addEventListener("change", function () {
        applyTheme(select.value, true);
      });
    }

    // Live theme preview in /setup wizard
    var setupTheme = document.getElementById("setup-default-theme");
    if (setupTheme) {
      setupTheme.addEventListener("change", function () {
        applyTheme(setupTheme.value, false);
      });
    }

    // Interactive CLI terminal
    var cliForm = document.getElementById("cli-form");
    var cliInput = document.getElementById("cli-input");
    var cliOutput = document.getElementById("cli-output");
    if (cliForm && cliInput && cliOutput) {
      var history = [];
      var historyIdx = -1;

      cliInput.addEventListener("keydown", function (ev) {
        if (ev.key === "ArrowUp" && history.length > 0) {
          ev.preventDefault();
          if (historyIdx < history.length - 1) historyIdx++;
          cliInput.value = history[history.length - 1 - historyIdx] || "";
        } else if (ev.key === "ArrowDown") {
          ev.preventDefault();
          if (historyIdx > 0) {
            historyIdx--;
            cliInput.value = history[history.length - 1 - historyIdx] || "";
          } else {
            historyIdx = -1;
            cliInput.value = "";
          }
        }
      });

      cliForm.addEventListener("submit", function (ev) {
        ev.preventDefault();
        var cmd = cliInput.value.trim();
        if (!cmd) return;

        history.push(cmd);
        historyIdx = -1;
        cliInput.value = "";

        if (cmd === "clear") {
          cliOutput.innerHTML = "";
          return;
        }

        var cmdLine = document.createElement("div");
        cmdLine.className = "cli-line-cmd mono";
        cmdLine.textContent = "guest@node:~$ " + cmd;
        cliOutput.appendChild(cmdLine);

        var headers = { "Content-Type": "application/json" };
        if (window.SimpleCMSTurnstile && typeof window.SimpleCMSTurnstile.getToken === "function") {
          var tsTok = window.SimpleCMSTurnstile.getToken("cli");
          if (tsTok) headers["X-Turnstile-Token"] = tsTok;
        }

        fetch("/api/cli", {
          method: "POST",
          headers: headers,
          body: JSON.stringify({ command: cmd })
        })
          .then(function (res) {
            return res.json();
          })
          .then(function (data) {
            if (window.SimpleCMSTurnstile && typeof window.SimpleCMSTurnstile.reset === "function") {
              window.SimpleCMSTurnstile.reset();
            }
            if (data.theme && applyTheme(data.theme, true)) {
              // Theme applied
            }
            if (data.bg_scene && window.SimpleCMSBg && typeof window.SimpleCMSBg.setScene === "function") {
              window.SimpleCMSBg.setScene(data.bg_scene);
            } else if (data.background && window.SimpleCMSBg && typeof window.SimpleCMSBg.setMode === "function") {
              window.SimpleCMSBg.setMode(data.background, true);
            }
            if (data.navigate) {
              window.location.href = data.navigate;
              return;
            }
            var resLine = document.createElement("div");
            resLine.className = "cli-line-res mono";
            resLine.textContent = data.output || "";
            cliOutput.appendChild(resLine);
            cliOutput.scrollTop = cliOutput.scrollHeight;
          })
          .catch(function () {
            var errLine = document.createElement("div");
            errLine.className = "cli-line-res mono";
            errLine.textContent = i18nData["js.conn_error"] || "error: connection interrupted";
            cliOutput.appendChild(errLine);
          });
      });
    }

    // Live SSE HUD telemetry
    var hudUptime = document.getElementById("hud-uptime");
    var hudRam = document.getElementById("hud-ram");
    var hudRamBar = document.getElementById("hud-ram-bar");
    var hudReaders = document.getElementById("hud-readers");
    if (hudUptime && typeof EventSource !== "undefined") {
      var es = new EventSource("/api/sse/metrics");
      es.addEventListener("telemetry", function (ev) {
        try {
          var m = JSON.parse(ev.data);
          if (hudUptime) hudUptime.textContent = m.uptime_sec + "s";
          if (hudRam && m.mem_alloc_bytes) {
            var mb = (m.mem_alloc_bytes / (1024 * 1024)).toFixed(1);
            hudRam.textContent = mb + " MB";
            if (hudRamBar) {
              var pct = Math.min(100, Math.max(8, Math.round((m.mem_alloc_bytes / (128 * 1024 * 1024)) * 100)));
              hudRamBar.style.width = pct + "%";
            }
          }
          if (hudReaders && typeof m.active_readers === "number") {
            hudReaders.textContent = String(m.active_readers);
          }
        } catch (e) {}
      });
    }

    // Admin live SSE backend log terminal
    var logTerm = document.getElementById("admin-sse-logs");
    if (logTerm && typeof EventSource !== "undefined") {
      var sseURL = logTerm.getAttribute("data-sse-url") || "/_sysadmin/sse/logs";
      var logES = new EventSource(sseURL);
      logES.addEventListener("log", function (ev) {
        try {
          var payload = JSON.parse(ev.data);
          var line = document.createElement("div");
          var status = payload.status || 200;
          var cls = "admin-log-line mono ";
          if (status >= 500) cls += "err";
          else if (status >= 400) cls += "warn";
          else cls += "ok";
          line.className = cls;
          line.textContent = payload.line || ev.data;
          logTerm.appendChild(line);
          while (logTerm.children.length > 150) {
            logTerm.removeChild(logTerm.firstChild);
          }
          logTerm.scrollTop = logTerm.scrollHeight;
        } catch (e) {}
      });
    }

    // Live character counters for SEO fields (CSP-safe external script)
    var counters = document.querySelectorAll("[data-char-counter]");
    counters.forEach(function (input) {
      var targetId = input.getAttribute("data-char-counter");
      var maxLen = parseInt(input.getAttribute("data-char-max") || "160", 10);
      var counterEl = targetId ? document.getElementById(targetId) : null;
      if (!counterEl) return;
      var updateCount = function () {
        var n = input.value.length;
        counterEl.textContent = n + "/" + maxLen;
        counterEl.style.color = n > maxLen ? "var(--danger)" : "var(--text-muted)";
      };
      updateCount();
      input.addEventListener("input", updateCount);
    });
  });
})();
