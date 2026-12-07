(function () {
  var widgetMap = {};

  function resolveWidgetTheme() {
    var attr = (document.documentElement.getAttribute("data-theme") || "gnome-dark").toLowerCase();
    return attr.indexOf("light") !== -1 ? "light" : "dark";
  }

  function renderAllWidgets() {
    if (typeof window.turnstile === "undefined") {
      return;
    }
    var containers = document.querySelectorAll(".js-cf-turnstile");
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

  function resetAllWidgets() {
    if (typeof window.turnstile === "undefined") {
      return;
    }
    var containers = document.querySelectorAll(".js-cf-turnstile[data-widget-id]");
    for (var i = 0; i < containers.length; i++) {
      var wid = containers[i].getAttribute("data-widget-id");
      try {
        window.turnstile.reset(wid);
      } catch (e) {}
    }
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
    // Poll briefly until deferred Turnstile api.js finishes loading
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

    // Re-render / reset widgets on HTMX swaps and theme switches
    document.body.addEventListener("htmx:afterSwap", function () {
      resetAllWidgets();
      renderAllWidgets();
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
