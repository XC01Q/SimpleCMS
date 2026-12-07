(function () {
  var allowed = {
    "gnome-dark": true,
    "blueprint-cyan": true,
    "gits-phosphor": true,
    "dedsec-crimson": true,
    "night-city": true
  };
  var theme = null;
  try {
    theme = localStorage.getItem("simplecms_theme");
  } catch (e) {}
  if (!theme || !allowed[theme]) {
    var meta = document.querySelector('meta[name="default-theme"]');
    theme = meta && allowed[meta.content] ? meta.content : "gnome-dark";
  }
  document.documentElement.setAttribute("data-theme", theme);
})();
