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
  const g2 = (k, fb, d) => pCol(cs.getPropertyValue(k) || cs.getPropertyValue(fb), d);
  return { bg: g("--bg", [.09, .09, .1]), stops: [g2("--bg-art-1", "--accent", [.21, .52, .89]), g2("--bg-art-2", "--success", [.18, .76, .49]), g2("--bg-art-3", "--warn", [1, .47, 0]), g2("--bg-art-4", "--danger", [.88, .11, .14])] };
}

export function fillPalBuf(out12, pStops, nStops, bl, outStops) {
  for (let i = 0; i < 4; i++) {
    const a = pStops[i], b = nStops[i], k = i * 3;
    const r = a[0] + (b[0] - a[0]) * bl, g = a[1] + (b[1] - a[1]) * bl, blv = a[2] + (b[2] - a[2]) * bl;
    out12[k] = r; out12[k + 1] = g; out12[k + 2] = blv;
    if (outStops) { outStops[i][0] = r; outStops[i][1] = g; outStops[i][2] = blv; }
  }
  return out12;
}

export function ulCache(gl, prog, names) {
  const u = {};
  for (let i = 0; i < names.length; i++) u[names[i]] = gl.getUniformLocation(prog, names[i]);
  return u;
}

export function createGLHelpers(getGL, objs) {
  const tr = (k, o) => { if (o) objs.set(o, k); return o; };
  const del = o => {
    const gl = getGL();
    if (!o || !gl) return;
    const k = objs.get(o); objs.delete(o);
    if (k === "buf") gl.deleteBuffer(o);
    else if (k === "vao") gl.deleteVertexArray(o);
    else if (k === "prog") gl.deleteProgram(o);
    else if (k === "tex") gl.deleteTexture(o);
    else if (k === "fbo") gl.deleteFramebuffer(o);
    else if (k === "rb") gl.deleteRenderbuffer(o);
  };
  const mkS = (ty, src) => {
    const gl = getGL(), s = gl.createShader(ty);
    gl.shaderSource(s, src); gl.compileShader(s);
    if (!gl.getShaderParameter(s, gl.COMPILE_STATUS)) { gl.deleteShader(s); throw new Error("sh"); }
    return s;
  };
  const mkP = (vs, fs) => {
    const gl = getGL(), s1 = mkS(gl.VERTEX_SHADER, vs);
    let s2; try { s2 = mkS(gl.FRAGMENT_SHADER, fs); } catch (e) { gl.deleteShader(s1); throw e; }
    const p = gl.createProgram();
    gl.attachShader(p, s1); gl.attachShader(p, s2); gl.linkProgram(p);
    gl.deleteShader(s1); gl.deleteShader(s2);
    if (!gl.getProgramParameter(p, gl.LINK_STATUS)) { gl.deleteProgram(p); throw new Error("link"); }
    return tr("prog", p);
  };
  return { tr, del, mkP };
}

export function createRingSampler(cap = 20) {
  const buf = new Float32Array(cap);
  let idx = 0, sum = 0, cnt = 0, avg = 0;
  return {
    get avg() { return avg; },
    push(ms) {
      if (cnt === cap) sum -= buf[idx]; else cnt++;
      buf[idx] = ms; sum += ms; idx = (idx + 1) % cap;
      avg = sum / cnt;
      return cnt === cap ? avg : -1;
    },
    reset() { idx = 0; sum = 0; cnt = 0; },
  };
}

const _p = new Float32Array(16), _r = new Float32Array(16), _m = new Float32Array(16);

function perspTo(o, fov, a, n, f) {
  const t = 1 / Math.tan(fov * 0.5), nf = 1 / (n - f);
  o.fill(0);
  o[0] = t / a; o[5] = t; o[10] = (f + n) * nf; o[11] = -1; o[14] = 2 * f * n * nf;
  return o;
}
function rotXYTo(o, rx, ry, z) {
  const cx = Math.cos(rx), sx = Math.sin(rx), cy = Math.cos(ry), sy = Math.sin(ry);
  o[0] = cy; o[1] = sx * sy; o[2] = cx * sy; o[3] = 0;
  o[4] = 0; o[5] = cx; o[6] = -sx; o[7] = 0;
  o[8] = -sy; o[9] = sx * cy; o[10] = cx * cy; o[11] = 0;
  o[12] = 0; o[13] = 0; o[14] = -z; o[15] = 1;
  return o;
}
function mulTo(o, a, b) {
  for (let c = 0; c < 4; c++) {
    const c4 = c * 4, b0 = b[c4], b1 = b[c4 + 1], b2 = b[c4 + 2], b3 = b[c4 + 3];
    o[c4] = a[0] * b0 + a[4] * b1 + a[8] * b2 + a[12] * b3;
    o[c4 + 1] = a[1] * b0 + a[5] * b1 + a[9] * b2 + a[13] * b3;
    o[c4 + 2] = a[2] * b0 + a[6] * b1 + a[10] * b2 + a[14] * b3;
    o[c4 + 3] = a[3] * b0 + a[7] * b1 + a[11] * b2 + a[15] * b3;
  }
  return o;
}

export const mat4 = {
  perspTo, rotXYTo, mulTo,
  persp: (fov, a, n, f) => perspTo(new Float32Array(16), fov, a, n, f),
  rotXY: (rx, ry, z) => rotXYTo(new Float32Array(16), rx, ry, z),
  mul: (a, b) => mulTo(new Float32Array(16), a, b),
  mvp: (fov, a, n, f, rx, ry, z) => mulTo(_m, perspTo(_p, fov, a, n, f), rotXYTo(_r, rx, ry, z)),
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
