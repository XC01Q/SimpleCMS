import { resolveBackgroundMode } from "/static/js/background.js";
import { bindInputHub } from "/static/js/bg/input.js";
import { seededRandom, parseBgHash, formatBgHash, readPal, mat4, initEngineState } from "/static/js/bg/math.js";
export { resolveBackgroundMode, seededRandom, parseBgHash, formatBgHash };

const MODES = ["scene", "rotate", "static", "off"];
const RM = ["surface+wireframe", "surface", "wireframe", "points"];
const BM = ["normal", "screen", "add", "overlay", "difference"];

export function createEngine(opts = {}) {
  const doc = typeof document !== "undefined" ? document : null;
  const win = typeof window !== "undefined" ? window : null;
  const nav = typeof navigator !== "undefined" ? navigator : null;
  const cv = opts.canvas || doc?.getElementById("bg-canvas") || null;
  let gl = null, c2d = null, post = null, disp = false, raf = 0, last = 0, sim = 0, w = 1280, h = 720, lost = false, man = opts.manifest || null, act = null, q = 3, slow = 0, rotT = 0;
  const objs = new Map(), mods = new Map(), samp = [];
  let pal = readPal(), pPal = pal, bl = 1;
  const mob = !!nav && (/Mobi|Android|iPhone|iPad/i.test(nav.userAgent || "") || !win?.matchMedia?.("(pointer: fine) and (min-width: 900px)").matches);
  const st = initEngineState(opts, doc, cv);
  const inp = { px: 0, py: 0, active: false, scrollY: 0, scrollDelta: 0, pulse: 0, pulseX: 0, pulseY: 0, keyPulse: 0, shake: 0, ax: 0, ay: 0, mood: 1, hiddenView: false };
  const tr = (k, o) => { if (o) objs.set(o, k); return o; };
  const del = o => {
    if (!o || !gl) return; const k = objs.get(o); objs.delete(o);
    if (k === "buf") gl.deleteBuffer(o); else if (k === "vao") gl.deleteVertexArray(o); else if (k === "prog") gl.deleteProgram(o); else if (k === "tex") gl.deleteTexture(o); else if (k === "fbo") gl.deleteFramebuffer(o);
  };
  const mkS = (ty, src) => { const s = gl.createShader(ty); gl.shaderSource(s, src); gl.compileShader(s); if (!gl.getShaderParameter(s, gl.COMPILE_STATUS)) throw new Error("sh"); return s; };
  const mkP = (vs, fs) => { const s1 = mkS(gl.VERTEX_SHADER, vs), s2 = mkS(gl.FRAGMENT_SHADER, fs), p = gl.createProgram(); gl.attachShader(p, s1); gl.attachShader(p, s2); gl.linkProgram(p); gl.deleteShader(s1); gl.deleteShader(s2); if (!gl.getProgramParameter(p, gl.LINK_STATUS)) { gl.deleteProgram(p); throw new Error("link"); } return tr("prog", p); };
  const ctxObj = () => {
    const src = st.paletteMode === "custom" ? st.customStops || pal.stops : pal.stops;
    return {
      prog: mkP, buf(d, u = gl.STATIC_DRAW, t = gl.ARRAY_BUFFER) { const b = tr("buf", gl.createBuffer()); gl.bindBuffer(t, b); gl.bufferData(t, d, u); return b; },
      vao: () => tr("vao", gl.createVertexArray()), del, rand: seededRandom(st.seed), mat4,
      palette: { bg: pal.bg, stops: pPal.stops.map((c, i) => [c[0] + (src[i][0] - c[0]) * bl, c[1] + (src[i][1] - c[1]) * bl, c[2] + (src[i][2] - c[2]) * bl]) }, quality: q,
    };
  };
  async function loadMan() { if (!man) man = await (await fetch("/static/js/bg/scenes.json")).json(); return man; }
  async function ensurePost() { if (!post && gl && st.bloom && q >= 3) { post = (await import("/static/js/bg/post.js")).createPost(gl, tr, del, mkP); post.setup(cv.width, cv.height, true); } }
  async function setScene(id, pr = "", sd = "") {
    const m = await loadMan(), en = (m.scenes || []).find(s => s.id === id) || m.scenes?.[0]; if (!en) return null;
    if (sd) st.seed = sd; st.scene = en.id; const ch = pr ? (en.presets || []).find(p => p.id === pr) : (en.presets || [])[0];
    st.preset = ch ? ch.id : ""; st.params = ch ? { ...ch.params } : {}; if (ch?.params?.renderMode) st.renderMode = ch.params.renderMode; if (ch?.params?.morph != null) st.morph = ch.params.morph;
    let mod = mods.get(en.id); if (!mod) { mod = (await import(`/static/js/bg/scenes/${en.file}`)).default; mods.set(en.id, mod); }
    act?.dispose?.(gl, ctxObj()); act = mod; mod.params = Object.assign(mod.params || {}, st.params);
    if (gl || c2d) { mod.init?.(gl, ctxObj(), st); mod.resize?.(w, h, ctxObj()); }
    return en;
  }
  function resize() {
    if (!cv) return; w = win?.innerWidth || 1280; h = win?.innerHeight || 720;
    const md = (nav?.hardwareConcurrency <= 4) || mob ? 1 : 1.5, dp = Math.min(win?.devicePixelRatio || 1, md);
    cv.width = Math.max(1, Math.floor(w * dp)); cv.height = Math.max(1, Math.floor(h * dp));
    if (gl) { gl.viewport(0, 0, cv.width, cv.height); post?.setup(cv.width, cv.height, q >= 3 && st.bloom); }
    if (c2d) c2d.setTransform(dp, 0, 0, dp, 0, 0); act?.resize?.(w, h, ctxObj());
  }
  const eff = () => resolveBackgroundMode({ requested: st.mode, reducedMotion: !!win?.matchMedia?.("(prefers-reduced-motion: reduce)").matches, saveData: !!(nav?.connection?.saveData), hardwareConcurrency: nav?.hardwareConcurrency, webglSupported: !!gl, canvas2dSupported: !!c2d });
  function drawGL(c, cw = cv.width, ch = cv.height) {
    const on = !!(st.bloom && post?.ready() && q >= 3), bm = Math.max(0, BM.indexOf(st.blendMode));
    if (on) post.begin(); else gl.bindFramebuffer(gl.FRAMEBUFFER, null);
    gl.viewport(0, 0, cw, ch); gl.clearColor(0, 0, 0, 0); gl.clear(gl.COLOR_BUFFER_BIT | gl.DEPTH_BUFFER_BIT); gl.enable(gl.BLEND);
    gl.blendFunc(!on && bm === 1 ? gl.ONE : gl.SRC_ALPHA, !on && bm === 1 ? gl.ONE_MINUS_SRC_COLOR : !on && bm === 2 ? gl.ONE : gl.ONE_MINUS_SRC_ALPHA);
    act.render?.(gl, st, c); if (on) post.end(cw, ch, st, bm, pal.bg);
  }
  function frame(ts) {
    raf = 0; if (disp || lost || inp.hiddenView) return; const em = eff();
    if ((em !== "scene" && em !== "rotate") || doc?.hidden || (doc?.hasFocus && !doc.hasFocus())) return;
    if (last && ts - last < (mob ? 33.3 : 16.2)) { raf = requestAnimationFrame(frame); return; }
    const dt = last ? Math.min(.1, (ts - last) / 1000) : .016; last = ts; sim += dt * st.speed * (st.quiet ? .38 : inp.mood);
    inp.pulse = Math.max(0, inp.pulse - dt * 1.4); inp.keyPulse = Math.max(0, inp.keyPulse - dt * 2.5); inp.shake = Math.max(0, (inp.shake || 0) - dt * 3.5); inp.scrollDelta *= .85; if (bl < 1) bl = Math.min(1, bl + dt * 2.4);
    if (em === "rotate" && man?.scenes?.length > 1 && (rotT += dt) >= st.rotateSec) { rotT = 0; const pl = man.scenes.filter(s => st.allowedScenes.includes(s.id)); const nx = pl[(pl.findIndex(s => s.id === st.scene) + 1) % Math.max(1, pl.length)]; if (nx) setScene(nx.id); }
    const t0 = performance.now();
    if (act) { const c = ctxObj(); act.update?.(sim, dt, inp, st, c); if (gl) drawGL(c); else if (c2d) { c2d.clearRect(0, 0, w, h); c2d.globalAlpha = st.quiet ? st.opacity * .45 : st.opacity; act.render2D?.(c2d, w, h, sim, inp, st, c); } }
    samp.push(performance.now() - t0); if (samp.length > 20) samp.shift();
    if (samp.length === 20) { if (samp.reduce((a, b) => a + b, 0) / 20 > (mob ? 28 : 18)) { samp.length = 0; if (q > 1) { q--; st.quality = q; post?.setup(cv.width, cv.height, q >= 3 && st.bloom); act?.init?.(gl, ctxObj(), st); } else if (++slow >= 2) { setMode("static", false); return; } } else slow = 0; }
    raf = requestAnimationFrame(frame);
  }
  function applyEff() { const em = eff(); doc?.documentElement.setAttribute("data-bg-effective", em); if ((em !== "scene" && em !== "rotate") || doc?.hidden || inp.hiddenView) { if (raf) { cancelAnimationFrame(raf); raf = 0; } if (gl) { gl.clearColor(0, 0, 0, 0); gl.clear(gl.COLOR_BUFFER_BIT); } if (c2d) c2d.clearRect(0, 0, w, h); } else if (!raf && !disp) { last = 0; raf = requestAnimationFrame(frame); } return em; }
  function setMode(m, p = true) { const v = String(m || "static").toLowerCase().replace("generative", "scene"); st.mode = MODES.includes(v) ? v : "static"; doc?.documentElement.setAttribute("data-bg", st.mode); if (p) try { localStorage.setItem("simplecms_bg", st.mode); } catch {} return applyEff(); }
  async function initGL() { if (!cv || opts.noWebGL) return; try { gl = cv.getContext("webgl2", { alpha: true, antialias: true, preserveDrawingBuffer: false, powerPreference: "low-power" }); } catch { gl = null; } if (gl) { st.backend = "webgl2"; resize(); await ensurePost(); return; } try { c2d = cv.getContext("2d", { alpha: true }); } catch { c2d = null; } if (c2d) { st.backend = "canvas2d"; resize(); } }
  const hub = bindInputHub(cv, st, inp, ev => { if (ev === "resize") resize(); else if (ev === "lost") { lost = true; if (raf) { cancelAnimationFrame(raf); raf = 0; } } else if (ev === "restored") { lost = false; initGL().then(() => setScene(st.scene, st.preset)).then(applyEff); } else applyEff(); }, () => { pPal = pal; pal = readPal(); bl = 0; });
  return {
    state: st, input: inp, RENDER_MODES: RM, BLEND_MODES: BM,
    async start() { await initGL(); await setScene(st.scene, st.preset); return applyEff(); },
    setMode, setScene,
    updateState(p) { Object.assign(st, p); if ("bloom" in p && gl) { if (st.bloom && !post) ensurePost(); else post?.setup(cv.width, cv.height, q >= 3 && st.bloom); } applyEff(); },
    randomize() { const r = seededRandom(Date.now() + ":" + Math.random()); return setScene(st.allowedScenes[(r() * st.allowedScenes.length) | 0] || st.scene, "", Math.floor(r() * 999999).toString(36)); },
    pulse(k, m) { inp.pulse = 1; if (m?.x != null) inp.pulseX = m.x; if (m?.y != null) inp.pulseY = m.y; if (m?.intensity) inp.keyPulse = Math.min(1, m.intensity); if (m?.shake) inp.shake = Math.min(1, m.shake); return k; },
    setAccelerometer: hub.setAccelerometer,
    async exportPNG(res = "1080p") { const m = await import("/static/js/bg/post.js"); return m.exportCanvasPNG(cv, st.scene, res, (rw, rh) => { post?.setup(rw, rh, q >= 3 && st.bloom); if (gl) drawGL(ctxObj(), rw, rh); else if (c2d && act) act.render2D?.(c2d, rw, rh, sim, inp, st, ctxObj()); }); },
    getShareHash: () => formatBgHash(st.scene, st.seed, st.preset),
    getStats: () => ({ mode: eff(), requested: st.mode, backend: st.backend, scene: st.scene, quality: q, glObjects: objs.size, disposed: disp }),
    dispose() { disp = true; if (raf) { cancelAnimationFrame(raf); raf = 0; } hub.destroy(); act?.dispose?.(gl, ctxObj()); post?.free(); for (const o of [...objs.keys()]) del(o); objs.clear(); act = null; },
  };
}
