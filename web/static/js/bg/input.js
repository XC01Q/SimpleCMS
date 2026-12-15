export function bindInputHub(cv, st, inp, onPauseResume, onTheme) {
  const fine = typeof window !== "undefined" && !!window.matchMedia?.("(pointer: fine) and (min-width: 900px)").matches;
  const ac = typeof AbortController !== "undefined" ? new AbortController() : null;
  const sg = ac?.signal;
  let acB = false, w = (typeof window !== "undefined" && window.innerWidth) || 1280, h = (typeof window !== "undefined" && window.innerHeight) || 720;

  if (typeof window !== "undefined" && cv) {
    const on = (t, e, fn, p) => t.addEventListener(e, fn, p ? { passive: true, signal: sg } : { signal: sg });
    on(window, "resize", () => { w = window.innerWidth || 1280; h = window.innerHeight || 720; onPauseResume("resize"); }, 1);
    on(document, "visibilitychange", () => onPauseResume("vis"));
    on(window, "focus", () => onPauseResume("focus"));
    on(window, "blur", () => onPauseResume("blur"));
    on(window, "scroll", () => { const y = window.scrollY || 0; inp.scrollDelta = y - inp.scrollY; inp.scrollY = y; }, 1);
    on(window, "pointerdown", (e) => { inp.pulse = 1; inp.pulseX = e.clientX / Math.max(1, w) * 2 - 1; inp.pulseY = 1 - e.clientY / Math.max(1, h) * 2; }, 1);
    on(window, "pointermove", (e) => { if (fine || e.pointerType === "touch") { inp.px = e.clientX / Math.max(1, w) * 2 - 1; inp.py = 1 - e.clientY / Math.max(1, h) * 2; inp.active = true; } }, 1);
    on(document, "input", (e) => {
      const t = e.target;
      if (t && t.tagName !== "TEXTAREA" && !t.isContentEditable && t.name !== "body_md" && t.name !== "body" && (t.id === "cli-input" || t.type === "search" || t.name === "q")) inp.keyPulse = 1;
    }, 1);
    on(document, "htmx:afterSwap", () => { const p = document.body?.dataset?.page || "node"; inp.mood = p === "node" ? 0.85 : document.body?.dataset?.admin === "true" ? 0.38 : 1; });
    on(cv, "webglcontextlost", (e) => { e.preventDefault(); onPauseResume("lost"); });
    on(cv, "webglcontextrestored", () => onPauseResume("restored"));
    if (typeof IntersectionObserver !== "undefined") {
      const io = new IntersectionObserver((es) => { inp.hiddenView = !!(es.length && !es[0].isIntersecting); onPauseResume("io"); });
      io.observe(cv);
      cv._bgIO = io;
    }
    const mo = new MutationObserver(() => onTheme());
    mo.observe(document.documentElement, { attributes: true, attributeFilter: ["data-theme"] });
    cv._bgMO = mo;
  }

  return {
    setAccelerometer(v) {
      st.accelerometer = !!v;
      if (v && !acB && typeof window !== "undefined") {
        acB = true;
        window.addEventListener("deviceorientation", (e) => { if (st.accelerometer) { inp.ax = (e.gamma || 0) / 45; inp.ay = (e.beta || 0) / 45; } }, { passive: true, signal: sg });
      }
    },
    destroy() { ac?.abort(); cv?._bgMO?.disconnect(); cv?._bgIO?.disconnect(); },
  };
}
