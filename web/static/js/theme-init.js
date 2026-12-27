(function () {
  var allowed = {
    "gnome-dark": true,
    "blueprint-cyan": true,
    "gits-phosphor": true,
    "dedsec-crimson": true,
    "night-city": true
  };
  var bgModes = { scene: true, rotate: true, static: true, off: true };
  var meta = document.querySelector('meta[name="default-theme"]');
  var theme = meta && allowed[meta.content] ? meta.content : "gnome-dark";
  var reduced = window.matchMedia && window.matchMedia("(prefers-reduced-motion: reduce)").matches;
  var animMeta = document.querySelector('meta[name="default-anim"]');
  var anim = reduced || (animMeta && animMeta.content === "off") ? "off" : "on";
  var pref = document.querySelector('meta[name="user-bg"]') || document.querySelector('meta[name="default-bg"]');
  var mode = pref && pref.content === "generative" ? "scene" : (pref ? pref.content : "");
  var bg = bgModes[mode] ? mode : "static";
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
