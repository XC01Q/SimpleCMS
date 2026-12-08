(function () {
  var allowed = {
    "gnome-dark": true,
    "blueprint-cyan": true,
    "gits-phosphor": true,
    "dedsec-crimson": true,
    "night-city": true
  };
  var theme = null;
  var anim = null;
  try {
    theme = localStorage.getItem("simplecms_theme");
    anim = localStorage.getItem("simplecms_anim");
  } catch (e) {}
  if (!theme || !allowed[theme]) {
    var meta = document.querySelector('meta[name="default-theme"]');
    theme = meta && allowed[meta.content] ? meta.content : "gnome-dark";
  }
  if (anim !== "on" && anim !== "off") {
    var reduced = window.matchMedia && window.matchMedia("(prefers-reduced-motion: reduce)").matches;
    if (reduced) {
      anim = "off";
    } else {
      var animMeta = document.querySelector('meta[name="default-anim"]');
      anim = animMeta && animMeta.content === "off" ? "off" : "on";
    }
  }
  document.documentElement.setAttribute("data-theme", theme);
  document.documentElement.setAttribute("data-anim", anim);
})();
