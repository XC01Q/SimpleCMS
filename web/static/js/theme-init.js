(function () {
  var allowed = {
    "gnome-dark": true,
    "blueprint-cyan": true,
    "gits-phosphor": true,
    "dedsec-crimson": true,
    "night-city": true
  };
  var bgModes = { scene: true, rotate: true, static: true, off: true };
  var theme = null;
  var anim = null;
  var bg = null;
  try {
    theme = localStorage.getItem("simplecms_theme");
    anim = localStorage.getItem("simplecms_anim");
    bg = localStorage.getItem("simplecms_bg");
  } catch (e) {}
  if (bg === "generative") bg = "scene";
  if (!theme || !allowed[theme]) {
    var meta = document.querySelector('meta[name="default-theme"]');
    theme = meta && allowed[meta.content] ? meta.content : "gnome-dark";
  }
  var reduced = window.matchMedia && window.matchMedia("(prefers-reduced-motion: reduce)").matches;
  if (anim !== "on" && anim !== "off") {
    if (reduced) {
      anim = "off";
    } else {
      var animMeta = document.querySelector('meta[name="default-anim"]');
      anim = animMeta && animMeta.content === "off" ? "off" : "on";
    }
  }
  if (/^#bg=[a-z0-9-]+:[^:\s]+/i.test(window.location.hash || "")) {
    bg = "scene";
  }
  if (!bg || !bgModes[bg]) {
    var userBgMeta = document.querySelector('meta[name="user-bg"]');
    var uv = userBgMeta && userBgMeta.content === "generative" ? "scene" : (userBgMeta ? userBgMeta.content : "");
    if (uv && bgModes[uv]) {
      bg = uv;
    } else {
      var bgMeta = document.querySelector('meta[name="default-bg"]');
      var dv = bgMeta && bgMeta.content === "generative" ? "scene" : (bgMeta ? bgMeta.content : "");
      bg = dv && bgModes[dv] ? dv : "static";
    }
  }
  var conn = navigator.connection || navigator.mozConnection || navigator.webkitConnection;
  var lowDevice = (typeof navigator.hardwareConcurrency === "number" && navigator.hardwareConcurrency > 0 && navigator.hardwareConcurrency <= 2);
  var effBg = bg === "off" ? "off" : (reduced || (conn && conn.saveData) || lowDevice ? "static" : bg);
  document.documentElement.setAttribute("data-theme", theme);
  document.documentElement.setAttribute("data-anim", anim);
  document.documentElement.setAttribute("data-bg", bg);
  document.documentElement.setAttribute("data-bg-effective", effBg);
  function silenceVT(ev) {
    var vt = ev && ev.viewTransition;
    if (!vt) return;
    if (vt.ready && vt.ready.catch) vt.ready.catch(function () {});
    if (vt.updateCallbackDone && vt.updateCallbackDone.catch) vt.updateCallbackDone.catch(function () {});
    if (vt.finished && vt.finished.catch) vt.finished.catch(function () {});
  }
  window.addEventListener("pageswap", silenceVT);
  window.addEventListener("pagereveal", silenceVT);
})();
