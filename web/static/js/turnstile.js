(function () {
  var widgetMap = {};

  function resolveWidgetTheme() {
    var attr = (document.documentElement.getAttribute("data-theme") || "gnome-dark").toLowerCase();
    return attr.indexOf("light") !== -1 ? "light" : "dark";
  }

  function collectMatching(root, selector) {
    var scope = root || document;
    var list = [];
    if (scope.matches && scope.matches(selector)) {
      list.push(scope);
    }
    if (scope.querySelectorAll) {
      var found = scope.querySelectorAll(selector);
      for (var i = 0; i < found.length; i++) list.push(found[i]);
    }
    return list;
  }

  function renderWidgetsIn(root) {
    if (typeof window.turnstile === "undefined") {
      return;
    }
    var containers = collectMatching(root, ".js-cf-turnstile");
    for (var i = 0; i < containers.length; i++) {
      var el = containers[i];
      var sitekey = el.getAttribute("data-sitekey");
      if (!sitekey) continue;
      if (el.getAttribute("data-widget-id")) continue;

      var action = el.getAttribute("data-action") || "";
      var mode = el.getAttribute("data-mode") || "managed";
      var opts = {
        sitekey: sitekey,
        theme: resolveWidgetTheme(),
        action: action
      };
      if (mode === "invisible") {
        opts.size = "invisible";
      } else if (mode === "non-interactive") {
        opts.appearance = "interaction-only";
      }

      var wid = window.turnstile.render(el, opts);
      el.setAttribute("data-widget-id", wid);
      widgetMap[action || "default"] = wid;
    }
  }

  function renderAllWidgets() {
    renderWidgetsIn(document);
  }

  function resetWidgetsIn(root) {
    if (typeof window.turnstile === "undefined") {
      return;
    }
    var containers = collectMatching(root, ".js-cf-turnstile[data-widget-id]");
    for (var i = 0; i < containers.length; i++) {
      var wid = containers[i].getAttribute("data-widget-id");
      try {
        window.turnstile.reset(wid);
      } catch (e) {}
    }
  }

  function pruneDetachedWidgets() {
    Object.keys(widgetMap).forEach(function (k) {
      var wid = widgetMap[k];
      if (!document.querySelector('.js-cf-turnstile[data-widget-id="' + wid + '"]')) {
        delete widgetMap[k];
      }
    });
  }

  function resetAllWidgets() {
    resetWidgetsIn(document);
  }

  window.SimpleCMSTurnstile = {
    onLoad: renderAllWidgets,
    getToken: function (scope) {
      if (typeof window.turnstile !== "undefined" && widgetMap[scope]) {
        return window.turnstile.getResponse(widgetMap[scope]) || "";
      }
      var input = document.querySelector('.js-cf-turnstile input[name="cf-turnstile-response"]');
      return input ? input.value : "";
    },
    reset: resetAllWidgets
  };

  document.addEventListener("DOMContentLoaded", function () {
    // Poll only when a Turnstile widget exists on the current page.
    if (document.querySelector(".js-cf-turnstile")) {
      var attempts = 0;
      var timer = setInterval(function () {
        attempts++;
        if (typeof window.turnstile !== "undefined") {
          clearInterval(timer);
          renderAllWidgets();
        } else if (attempts > 50) {
          clearInterval(timer);
        }
      }, 100);
    }

    // Re-render / reset widgets strictly inside the swapped target.
    document.body.addEventListener("htmx:afterSwap", function (ev) {
      var target = ev.detail && ev.detail.target ? ev.detail.target : null;
      pruneDetachedWidgets();
      if (target && (target.matches?.(".js-cf-turnstile") || target.querySelector?.(".js-cf-turnstile"))) {
        resetWidgetsIn(target);
        renderWidgetsIn(target);
      }
    });

    var themeSelect = document.getElementById("theme-switcher");
    if (themeSelect) {
      themeSelect.addEventListener("change", function () {
        if (typeof window.turnstile === "undefined") return;
        var containers = document.querySelectorAll(".js-cf-turnstile[data-widget-id]");
        for (var i = 0; i < containers.length; i++) {
          var wid = containers[i].getAttribute("data-widget-id");
          try {
            window.turnstile.remove(wid);
          } catch (e) {}
          containers[i].removeAttribute("data-widget-id");
        }
        widgetMap = {};
        renderAllWidgets();
      });
    }
  });
})();
