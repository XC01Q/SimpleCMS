// SimpleCMS Generative Neuro-Field & PCB Background (ES module, <= 12 KB)
const MODES = ["generative", "static", "off"];

export function resolveBackgroundMode(env = {}) {
  const req = String(env.requested || "generative").toLowerCase();
  if (req === "off") return "off";
  if (env.reducedMotion || env.saveData) return "static";
  if (typeof env.hardwareConcurrency === "number" && env.hardwareConcurrency > 0 && env.hardwareConcurrency <= 2) return "static";
  if (env.canvasSupported === false) return "static";
  return req === "static" ? "static" : "generative";
}

const seedRand = (s) => {
  let h = 2166136261 >>> 0;
  for (let i = 0; i < s.length; i++) h = Math.imul(h ^ s.charCodeAt(i), 16777619);
  let a = h >>> 0;
  return () => {
    a = (a + 0x6d2b79f5) | 0;
    let t = Math.imul(a ^ (a >>> 15), 1 | a);
    t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
};

const parseCol = (raw, fb) => {
  const s = (raw || "").trim();
  if (s[0] === "#") {
    let x = s.slice(1);
    if (x.length === 3) x = x[0] + x[0] + x[1] + x[1] + x[2] + x[2];
    if (x.length >= 6) return [parseInt(x.slice(0, 2), 16), parseInt(x.slice(2, 4), 16), parseInt(x.slice(4, 6), 16)];
  }
  const m = s.match(/rgba?\(\s*(\d+)\s*[,\s]\s*(\d+)\s*[,\s]\s*(\d+)/i);
  return m ? [+m[1], +m[2], +m[3]] : fb;
};

const rgba = (c, a) => `rgba(${c[0]},${c[1]},${c[2]},${a.toFixed(3)})`;
const mix = (a, b, t) => [0, 1, 2].map((i) => Math.round(a[i] + (b[i] - a[i]) * t));

function mkNoise(rand) {
  const p = new Uint8Array(512), v = new Float32Array(256);
  for (let i = 0; i < 256; i++) { p[i] = i; v[i] = rand(); }
  for (let i = 255; i > 0; i--) { const j = Math.floor(rand() * (i + 1)), tmp = p[i]; p[i] = p[j]; p[j] = tmp; }
  for (let i = 0; i < 256; i++) p[i + 256] = p[i];
  return (x, y) => {
    const xi = Math.floor(x) & 255, yi = Math.floor(y) & 255, xf = x - Math.floor(x), yf = y - Math.floor(y);
    const u = xf * xf * (3 - 2 * xf), w = yf * yf * (3 - 2 * yf);
    const x1 = v[p[p[xi] + yi]] + (v[p[p[xi + 1] + yi]] - v[p[p[xi] + yi]]) * u;
    const x2 = v[p[p[xi] + yi + 1]] + (v[p[p[xi + 1] + yi + 1]] - v[p[p[xi] + yi + 1]]) * u;
    return x1 + (x2 - x1) * w;
  };
}

function readPalette() {
  const cs = getComputedStyle(document.documentElement), g = (k, d) => parseCol(cs.getPropertyValue(k), d);
  return { bg: g("--bg", [22, 22, 24]), acc: g("--accent", [53, 132, 228]), tr: g("--trace-color", [60, 120, 200]), nd: g("--trace-node", [100, 170, 255]), ok: g("--success", [46, 194, 126]) };
}

export function initBackground() {
  const canvas = document.getElementById("bg-canvas");
  if (!canvas) return null;
  let ctx = null;
  try { ctx = canvas.getContext("2d", { alpha: true }); } catch { ctx = null; }

  const rand = seedRand(canvas.dataset.bgSeed || "simplecms-node");
  const noise = mkNoise(rand);
  const admin = document.body?.getAttribute("data-admin") === "true";

  let grain = null;
  if (ctx) {
    const gc = document.createElement("canvas");
    gc.width = gc.height = 96;
    const gx = gc.getContext("2d");
    if (gx) {
      const img = gx.createImageData(96, 96);
      for (let i = 0; i < img.data.length; i += 4) {
        const g = rand() > 0.5 ? 255 : 0;
        img.data[i] = img.data[i + 1] = img.data[i + 2] = g;
        img.data[i + 3] = Math.floor(rand() * 14);
      }
      gx.putImageData(img, 0, 0);
      grain = ctx.createPattern(gc, "repeat");
    }
  }

  let pal = readPalette(), prevPal = pal, blend = 1, w = 0, h = 0, q = 1, traces = [], pkts = [], pts = [];
  let inView = true, focus = document.hasFocus ? document.hasFocus() : true, raf = 0, lastTs = 0, simT = 0, slow = 0;
  const samples = [], ptr = { x: -9999, y: -9999, on: false };
  const fine = !!window.matchMedia?.("(pointer: fine) and (min-width: 900px)").matches;

  function build() {
    const cell = 44, cols = Math.max(8, (w / cell) | 0), rows = Math.max(6, (h / cell) | 0);
    traces = Array.from({ length: Math.round((admin ? 12 : 24) * q) }, () => {
      let cx = (rand() * cols) | 0, cy = (rand() * rows) | 0;
      const list = [{ x: cx * cell, y: cy * cell }], segs = 3 + ((rand() * 4) | 0);
      for (let s = 0; s < segs; s++) {
        const d = (rand() * 3) | 0, st = 1 + ((rand() * 3) | 0);
        if (d === 0) cx = (cx + (rand() > 0.5 ? st : -st) + cols) % cols;
        else if (d === 1) cy = (cy + (rand() > 0.5 ? st : -st) + rows) % rows;
        else { cx = (cx + (rand() > 0.5 ? 1 : -1) + cols) % cols; cy = (cy + (rand() > 0.5 ? 1 : -1) + rows) % rows; }
        list.push({ x: cx * cell, y: cy * cell });
      }
      return { pts: list, ph: rand() * 6.28, sp: 0.22 + rand() * 0.28, acc: rand() > 0.65 };
    });
    pkts = Array.from({ length: Math.round((admin ? 6 : 16) * q) }, (_, i) => ({ tr: i % traces.length, pos: rand(), sp: 0.14 + rand() * 0.22, ok: rand() > 0.72 }));
    pts = Array.from({ length: Math.round((admin ? 18 : 42) * q) }, () => ({ u: rand(), v: rand(), r: 1.1 + rand() * 1.4, ph: rand() * 6.28 }));
  }

  function resize() {
    w = window.innerWidth || document.documentElement.clientWidth || 1280;
    h = window.innerHeight || document.documentElement.clientHeight || 720;
    const dpr = Math.min(window.devicePixelRatio || 1, 1.5);
    canvas.width = Math.max(1, Math.floor(w * dpr));
    canvas.height = Math.max(1, Math.floor(h * dpr));
    if (ctx) ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
    build();
  }

  function effectiveMode() {
    const conn = navigator.connection || navigator.mozConnection || navigator.webkitConnection;
    return resolveBackgroundMode({
      requested: document.documentElement.getAttribute("data-bg") || "generative",
      reducedMotion: !!window.matchMedia?.("(prefers-reduced-motion: reduce)").matches,
      saveData: !!conn?.saveData,
      hardwareConcurrency: typeof navigator.hardwareConcurrency === "number" ? navigator.hardwareConcurrency : 4,
      canvasSupported: !!ctx
    });
  }

  function applyMode() {
    const eff = effectiveMode();
    document.documentElement.setAttribute("data-bg-effective", eff);
    const btn = document.getElementById("bg-toggle");
    if (btn) {
      const k = eff === "off" ? "Off" : eff === "static" ? "Static" : "Gen";
      btn.textContent = btn.dataset["label" + k] || `[BG: ${k.toUpperCase()}]`;
      btn.setAttribute("data-bg-mode", eff);
    }
    if (eff !== "generative") { if (raf) { cancelAnimationFrame(raf); raf = 0; } if (ctx) ctx.clearRect(0, 0, w, h); }
    else if (!raf) { lastTs = 0; raf = requestAnimationFrame(frame); }
    return eff;
  }

  function setMode(mode, persist = true) {
    const norm = MODES.includes(mode) ? mode : "generative";
    document.documentElement.setAttribute("data-bg", norm);
    if (persist) try { localStorage.setItem("simplecms_bg", norm); } catch {}
    return applyMode();
  }

  function frame(ts) {
    raf = 0;
    if (effectiveMode() !== "generative" || document.hidden || !focus || !inView || !ctx) return;
    if (lastTs && ts - lastTs < 33.3) { raf = requestAnimationFrame(frame); return; }
    const dt = lastTs ? Math.min(0.1, (ts - lastTs) / 1000) : 0.033;
    lastTs = ts;
    simT += dt * (admin ? 0.42 : 1);

    const t0 = performance.now();
    if (blend < 1) blend = Math.min(1, blend + dt * 2.4);
    const cBg = mix(prevPal.bg, pal.bg, blend), cAcc = mix(prevPal.acc, pal.acc, blend), cTr = mix(prevPal.tr, pal.tr, blend);
    const cNd = mix(prevPal.nd, pal.nd, blend), cOk = mix(prevPal.ok, pal.ok, blend), aScale = admin ? 0.45 : 1;
    ctx.clearRect(0, 0, w, h);

    for (const p of pts) {
      const n = noise(p.u * 3.2 + simT * 0.14, p.v * 3.2 - simT * 0.1), ang = n * 6.283;
      let px = p.u * w + Math.cos(ang + simT * 0.35 + p.ph) * 26, py = p.v * h + Math.sin(ang + simT * 0.3 + p.ph) * 22;
      if (ptr.on) {
        const dx = px - ptr.x, dy = py - ptr.y, d2 = dx * dx + dy * dy;
        if (d2 < 25600 && d2 > 4) { const d = Math.sqrt(d2), push = (1 - d / 160) * 18; px += (dx / d) * push; py += (dy / d) * push; }
      }
      ctx.fillStyle = rgba(n > 0.58 ? cAcc : cNd, (0.08 + 0.12 * n) * aScale);
      ctx.beginPath(); ctx.arc(px, py, p.r * (0.85 + n * 0.7), 0, 6.283); ctx.fill();
    }

    ctx.lineWidth = 1.1;
    for (const tr of traces) {
      const life = 0.5 + 0.5 * Math.sin(simT * tr.sp + tr.ph);
      if (life < 0.08) continue;
      const ba = (0.08 + life * 0.2) * aScale;
      ctx.strokeStyle = rgba(tr.acc ? cAcc : cTr, ba);
      ctx.beginPath(); ctx.moveTo(tr.pts[0].x, tr.pts[0].y);
      for (let k = 1; k < tr.pts.length; k++) ctx.lineTo(tr.pts[k].x, tr.pts[k].y);
      ctx.stroke();
      const end = tr.pts[tr.pts.length - 1];
      ctx.fillStyle = rgba(tr.acc ? cAcc : cNd, ba * 1.45);
      ctx.beginPath(); ctx.arc(end.x, end.y, 2.2, 0, 6.283); ctx.fill();
    }

    for (const pk of pkts) {
      pk.pos = (pk.pos + pk.sp * dt * (admin ? 0.5 : 1)) % 1;
      const tr = traces[pk.tr];
      if (!tr || tr.pts.length < 2) continue;
      const segs = tr.pts.length - 1, f = pk.pos * segs, i = Math.min(segs - 1, Math.floor(f)), t = f - i;
      const a = tr.pts[i], b = tr.pts[i + 1], x = a.x + (b.x - a.x) * t, y = a.y + (b.y - a.y) * t, col = pk.ok ? cOk : cAcc;
      ctx.fillStyle = rgba(col, 0.55 * aScale); ctx.beginPath(); ctx.arc(x, y, 2.1, 0, 6.283); ctx.fill();
      ctx.fillStyle = rgba(col, 0.14 * aScale); ctx.beginPath(); ctx.arc(x, y, 6.5, 0, 6.283); ctx.fill();
    }

    if (ptr.on && !admin) {
      const pg = ctx.createRadialGradient(ptr.x, ptr.y, 2, ptr.x, ptr.y, 150);
      pg.addColorStop(0, rgba(cAcc, 0.1)); pg.addColorStop(1, rgba(cAcc, 0));
      ctx.fillStyle = pg; ctx.fillRect(ptr.x - 150, ptr.y - 150, 300, 300);
    }
    if (grain) { ctx.fillStyle = grain; ctx.fillRect(0, 0, w, h); }
    const vig = ctx.createRadialGradient(w * 0.5, h * 0.45, Math.min(w, h) * 0.22, w * 0.5, h * 0.5, Math.max(w, h) * 0.78);
    vig.addColorStop(0, rgba(cBg, 0.08)); vig.addColorStop(1, rgba(cBg, 0.62));
    ctx.fillStyle = vig; ctx.fillRect(0, 0, w, h);

    samples.push(performance.now() - t0);
    if (samples.length > 12) samples.shift();
    if (samples.length === 12) {
      const avg = samples.reduce((s, v) => s + v, 0) / 12;
      if (avg > 24) {
        slow++; samples.length = 0;
        if (q > 0.5) { q = 0.5; build(); }
        else if (slow >= 2) { setMode("static", false); return; }
      } else slow = 0;
    }
    raf = requestAnimationFrame(frame);
  }

  resize();
  window.addEventListener("resize", resize, { passive: true });
  document.addEventListener("visibilitychange", applyMode);
  window.addEventListener("focus", () => { focus = true; applyMode(); });
  window.addEventListener("blur", () => { focus = false; });
  if (typeof IntersectionObserver !== "undefined") new IntersectionObserver((es) => { inView = !es.length || es[0].isIntersecting; applyMode(); }).observe(canvas);
  if (fine) {
    window.addEventListener("mousemove", (e) => { ptr.x = e.clientX; ptr.y = e.clientY; ptr.on = true; }, { passive: true });
    window.addEventListener("mouseleave", () => { ptr.on = false; });
  }
  new MutationObserver((ms) => {
    for (const m of ms) {
      if (m.attributeName === "data-theme") { prevPal = pal; pal = readPalette(); blend = 0; }
      else if (m.attributeName === "data-bg") applyMode();
    }
  }).observe(document.documentElement, { attributes: true, attributeFilter: ["data-theme", "data-bg"] });

  document.getElementById("bg-toggle")?.addEventListener("click", () => {
    const cur = document.documentElement.getAttribute("data-bg") || "generative";
    setMode(MODES[(MODES.indexOf(cur) + 1) % MODES.length], true);
  });

  applyMode();
  const api = {
    resolveMode: resolveBackgroundMode,
    getMode: () => document.documentElement.getAttribute("data-bg-effective") || effectiveMode(),
    getRequestedMode: () => document.documentElement.getAttribute("data-bg") || "generative",
    setMode,
    getStats: () => ({ quality: q, traces: traces.length, packets: pkts.length, drawSamples: [...samples] })
  };
  window.SimpleCMSBg = api;
  return api;
}

if (typeof document !== "undefined") {
  if (document.readyState === "loading") document.addEventListener("DOMContentLoaded", initBackground);
  else initBackground();
}
