(function () {
  var allowed = {
    "gnome-dark": true,
    "blueprint-cyan": true,
    "gits-phosphor": true,
    "dedsec-crimson": true,
    "night-city": true
  };
  var bgModes = { generative: true, static: true, off: true };
  var theme = null;
  var anim = null;
  var bg = null;
  try {
    theme = localStorage.getItem("simplecms_theme");
    anim = localStorage.getItem("simplecms_anim");
    bg = localStorage.getItem("simplecms_bg");
  } catch (e) {}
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
  if (!bg || !bgModes[bg]) {
    var bgMeta = document.querySelector('meta[name="default-bg"]');
    bg = bgMeta && bgModes[bgMeta.content] ? bgMeta.content : "generative";
  }
  var conn = navigator.connection || navigator.mozConnection || navigator.webkitConnection;
  var lowDevice = (typeof navigator.hardwareConcurrency === "number" && navigator.hardwareConcurrency > 0 && navigator.hardwareConcurrency <= 2);
  var effBg = bg === "off" ? "off" : (reduced || (conn && conn.saveData) || lowDevice ? "static" : bg);
  document.documentElement.setAttribute("data-theme", theme);
  document.documentElement.setAttribute("data-anim", anim);
  document.documentElement.setAttribute("data-bg", bg);
  document.documentElement.setAttribute("data-bg-effective", effBg);
})();
