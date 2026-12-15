export function seededRandom(s) {
  let h = 2166136261 >>> 0, x = String(s || "simplecms");
  for (let i = 0; i < x.length; i++) h = Math.imul(h ^ x.charCodeAt(i), 16777619);
  let a = h >>> 0;
  return () => { a = (a + 0x6d2b79f5) | 0; let t = Math.imul(a ^ (a >>> 15), 1 | a); t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t; return ((t ^ (t >>> 14)) >>> 0) / 4294967296; };
}

export function parseBgHash(h) {
  const m = String(h || "").match(/^#bg=([a-z0-9-]+):([^:&\s]+)(?::([a-z0-9-]+))?$/i);
  return m ? { scene: m[1].toLowerCase(), seed: decodeURIComponent(m[2]), preset: m[3] ? m[3].toLowerCase() : "" } : null;
}

export function formatBgHash(sc, sd, pr) {
  const s = encodeURIComponent(sd || "node");
  return pr ? `#bg=${sc}:${s}:${pr}` : `#bg=${sc}:${s}`;
}

const pCol = (r, d) => {
  const s = (r || "").trim();
  if (s[0] === "#") { let x = s.slice(1); if (x.length === 3) x = x[0] + x[0] + x[1] + x[1] + x[2] + x[2]; if (x.length >= 6) return [parseInt(x.slice(0, 2), 16) / 255, parseInt(x.slice(2, 4), 16) / 255, parseInt(x.slice(4, 6), 16) / 255]; }
  const m = s.match(/rgba?\(\s*(\d+)\s*[,\s]\s*(\d+)\s*[,\s]\s*(\d+)/i);
  return m ? [+m[1] / 255, +m[2] / 255, +m[3] / 255] : d;
};

export function readPal() {
  if (typeof getComputedStyle === "undefined" || typeof document === "undefined") {
    return { bg: [.09, .09, .1], stops: [[.21, .52, .89], [.18, .76, .49], [1, .47, 0], [.88, .11, .14]] };
  }
  const cs = getComputedStyle(document.documentElement), g = (k, d) => pCol(cs.getPropertyValue(k), d);
  return { bg: g("--bg", [.09, .09, .1]), stops: [g("--accent", [.21, .52, .89]), g("--success", [.18, .76, .49]), g("--warn", [1, .47, 0]), g("--danger", [.88, .11, .14])] };
}

export const mat4 = {
  persp(fov, a, n, f) { const t = 1 / Math.tan(fov / 2), nf = 1 / (n - f); return new Float32Array([t / a, 0, 0, 0, 0, t, 0, 0, 0, 0, (f + n) * nf, -1, 0, 0, 2 * f * n * nf, 0]); },
  mul(a, b) { const o = new Float32Array(16); for (let c = 0; c < 4; c++) for (let r = 0; r < 4; r++) o[c * 4 + r] = a[r] * b[c * 4] + a[4 + r] * b[c * 4 + 1] + a[8 + r] * b[c * 4 + 2] + a[12 + r] * b[c * 4 + 3]; return o; },
  rotXY(rx, ry, z) { const cx = Math.cos(rx), sx = Math.sin(rx), cy = Math.cos(ry), sy = Math.sin(ry); return new Float32Array([cy, sx * sy, cx * sy, 0, 0, cx, -sx, 0, -sy, sx * cy, cx * cy, 0, 0, 0, -z, 1]); },
};

export function initEngineState(opts, doc, cv) {
  const meta = n => doc?.querySelector(`meta[name="${n}"]`)?.content || "";
  const st = {
    mode: opts.mode || "static", scene: opts.scene || meta("default-bg-scene") || "calabi-yau", preset: opts.preset || "",
    seed: opts.seed || cv?.dataset?.bgSeed || "simplecms-node",
    allowedScenes: (meta("allowed-bg-scenes") || "calabi-yau,clifford-attractor,lorenz,flow-field,torus-knot,superformula,lissajous-ribbons,domain-coloring,mandelbrot-julia,wave-interference,rose-spirograph,de-jong,aizawa,pcb-growth").split(",").map(s => s.trim()).filter(Boolean),
    rotateSec: Math.max(10, parseInt(meta("bg-rotate-sec") || "45", 10) || 45),
    renderMode: "surface+wireframe", blendMode: "screen", paletteMode: "theme", lineWidth: 1.2, opacity: .72,
    bloom: true, bloomStrength: .55, bloomRadius: 1.5, bloomThreshold: .45, autoRotate: true, speed: 1, morph: .35,
    accelerometer: false, quiet: doc?.body?.dataset?.admin === "true", quality: 3, backend: "none", params: {},
  };
  const hI = typeof location !== "undefined" ? parseBgHash(location.hash) : null;
  if (hI && st.allowedScenes.includes(hI.scene)) { st.scene = hI.scene; st.seed = hI.seed; st.preset = hI.preset; st.mode = "scene"; }
  return st;
}
