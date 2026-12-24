(function () {
  var allowedThemes = ["gnome-dark", "blueprint-cyan", "gits-phosphor", "dedsec-crimson", "night-city"];

  var themeColors = {
    "gnome-dark": "#161618",
    "blueprint-cyan": "#060d18",
    "gits-phosphor": "#070b0a",
    "dedsec-crimson": "#09090b",
    "night-city": "#0b0a08"
  };

  function applyTheme(name, persist) {
    if (allowedThemes.indexOf(name) === -1) {
      return false;
    }
    document.documentElement.setAttribute("data-theme", name);
    var tc = document.querySelector('meta[name="theme-color"]');
    if (tc && themeColors[name]) tc.setAttribute("content", themeColors[name]);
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

    // Live theme preview in /setup wizard (legacy select)
    var setupTheme = document.getElementById("setup-default-theme");
    if (setupTheme) {
      setupTheme.addEventListener("change", function () {
        applyTheme(setupTheme.value, false);
      });
    }

    // Visual theme swatch cards (setup & admin settings)
    var themeGrids = document.querySelectorAll(".theme-grid");
    themeGrids.forEach(function (grid) {
      var radios = grid.querySelectorAll('input[type="radio"][name="default_theme"]');
      var syncCards = function (val) {
        var cards = grid.querySelectorAll(".theme-card");
        cards.forEach(function (card) {
          var isMatch = card.getAttribute("data-theme-card") === val;
          card.classList.toggle("active", isMatch);
        });
      };
      radios.forEach(function (radio) {
        radio.addEventListener("change", function () {
          if (radio.checked) {
            syncCards(radio.value);
            applyTheme(radio.value, false);
          }
        });
      });
    });

    // Conditional database engine fields in /setup Advanced Settings
    var dbEngineSel = document.getElementById("db_engine");
    if (dbEngineSel) {
      var dbPortInput = document.getElementById("db_port");
      var updateDBFields = function () {
        var eng = (dbEngineSel.value || "sqlite").toLowerCase();
        var isNet = eng === "postgres" || eng === "mysql";
        document.querySelectorAll("[data-db-group]").forEach(function (el) {
          var grp = el.getAttribute("data-db-group");
          var show = (grp === "sqlite" && !isNet) || (grp === "network" && isNet);
          el.classList.toggle("hidden", !show);
          el.querySelectorAll("input, select, textarea").forEach(function (inp) {
            inp.disabled = !show;
          });
        });
        if (dbPortInput && !dbPortInput.value) {
          dbPortInput.placeholder = eng === "mysql" ? "3306" : "5432";
        }
      };
      updateDBFields();
      dbEngineSel.addEventListener("change", updateDBFields);
    }

    // CSRF-aware POST /setup/test-db probe
    var testDBBtn = document.getElementById("btn-test-db");
    var testDBRes = document.getElementById("test-db-result");
    if (testDBBtn && testDBRes) {
      testDBBtn.addEventListener("click", function () {
        var form = testDBBtn.closest("form");
        if (!form) return;
        var val = function (name) {
          var el = form.querySelector('[name="' + name + '"]');
          return el ? el.value : "";
        };
        var csrf = val("_csrf");
        var payload = {
          db_engine: val("db_engine") || "sqlite",
          db_path: val("db_path"),
          db_host: val("db_host"),
          db_port: parseInt(val("db_port") || "0", 10) || 0,
          db_name: val("db_name"),
          db_user: val("db_user"),
          db_password: val("db_password"),
          db_tls: val("db_tls") || "prefer"
        };
        testDBBtn.disabled = true;
        testDBRes.className = "db-test-status mono";
        testDBRes.textContent = testDBBtn.getAttribute("data-label-testing") || "...";

        fetch(testDBBtn.getAttribute("data-endpoint") || "/setup/test-db", {
          method: "POST",
          headers: {
            "Content-Type": "application/json",
            "X-CSRF-Token": csrf
          },
          body: JSON.stringify(payload)
        })
          .then(function (res) {
            return res.json();
          })
          .then(function (data) {
            if (data && data.ok) {
              testDBRes.className = "db-test-status mono ok";
              testDBRes.textContent = testDBBtn.getAttribute("data-label-ok") || "OK";
            } else {
              testDBRes.className = "db-test-status mono err";
              var prefix = testDBBtn.getAttribute("data-label-err") || "Error: ";
              testDBRes.textContent = prefix + ((data && data.error) ? data.error : "failed");
            }
          })
          .catch(function () {
            testDBRes.className = "db-test-status mono err";
            testDBRes.textContent = i18nData["js.conn_error"] || "error: connection interrupted";
          })
          .finally(function () {
            testDBBtn.disabled = false;
          });
      });
    }

    // Copy one-time recovery codes button (CSP-safe)
    document.querySelectorAll("[data-copy-target]").forEach(function (btn) {
      btn.addEventListener("click", function () {
        var targetId = btn.getAttribute("data-copy-target");
        var el = targetId ? document.getElementById(targetId) : null;
        if (!el) return;
        var items = el.querySelectorAll("[data-code]");
        var lines = [];
        if (items.length > 0) {
          items.forEach(function (it) { lines.push(it.textContent.trim()); });
        } else {
          lines.push(el.textContent.trim());
        }
        var text = lines.join("\n");
        var origLabel = btn.textContent;
        var copiedLabel = btn.getAttribute("data-copied-label") || "Copied";
        var markCopied = function () {
          btn.textContent = copiedLabel;
          setTimeout(function () { btn.textContent = origLabel; }, 1800);
        };
        if (navigator.clipboard && typeof navigator.clipboard.writeText === "function") {
          navigator.clipboard.writeText(text).then(markCopied).catch(function () {});
        } else {
          var ta = document.createElement("textarea");
          ta.value = text;
          ta.setAttribute("readonly", "");
          ta.style.position = "fixed";
          ta.style.left = "-9999px";
          document.body.appendChild(ta);
          ta.select();
          try { document.execCommand("copy"); markCopied(); } catch (e) {}
          document.body.removeChild(ta);
        }
      });
    });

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
        if (history.length > 200) history.shift();
        historyIdx = -1;
        cliInput.value = "";

        if (cmd === "clear") {
          cliOutput.textContent = "";
          return;
        }

        var cmdLine = document.createElement("div");
        cmdLine.className = "cli-line-cmd mono";
        cmdLine.textContent = "guest@node:~$ " + cmd;
        cliOutput.appendChild(cmdLine);
        while (cliOutput.children.length > 200) cliOutput.removeChild(cliOutput.firstChild);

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
            while (cliOutput.children.length > 200) cliOutput.removeChild(cliOutput.firstChild);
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
      window.addEventListener("pagehide", function () { es.close(); });
      es.addEventListener("telemetry", function (ev) {
        try {
          var m = JSON.parse(ev.data);
          if (hudUptime) hudUptime.textContent = m.uptime_sec + "s";
          if (hudRam && m.mem_alloc_bytes) {
            var mb = (m.mem_alloc_bytes / (1024 * 1024)).toFixed(1);
            hudRam.textContent = mb + " MB";
            if (hudRamBar) {
              var pct = Math.min(100, Math.max(8, Math.round((m.mem_alloc_bytes / (128 * 1024 * 1024)) * 100)));
              hudRamBar.style.transform = "scaleX(" + (pct / 100).toFixed(3) + ")";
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
      var logScrollPend = false;
      window.addEventListener("pagehide", function () { logES.close(); });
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
          if (!logScrollPend) {
            logScrollPend = true;
            requestAnimationFrame(function () {
              logScrollPend = false;
              logTerm.scrollTop = logTerm.scrollHeight;
            });
          }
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
