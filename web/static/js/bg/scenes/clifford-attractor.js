const VS = `#version 300 es
in vec2 p; in float v; out float vv;
uniform float uMorph; uniform vec2 uPtr; uniform float uPulse; uniform float uAsp; uniform float uRot;
void main(){
  float c = cos(uRot), s = sin(uRot);
  vec2 q = vec2(p.x * c - p.y * s, p.x * s + p.y * c);
  q += normalize(q + 0.001) * (sin(v * 6.28 + uMorph * 3.14) * 0.06 * uMorph + uPulse * 0.14);
  q += (q - uPtr) * (0.08 * exp(-length(q - uPtr) * 3.0));
  gl_Position = vec4(q.x / max(0.5, uAsp * 0.65), q.y * 0.68, 0.0, 1.0);
  gl_PointSize = 1.65;
  vv = v;
}`;
const FS = `#version 300 es
precision mediump float; in float vv;
uniform vec3 uC[4]; uniform float uA; out vec4 o;
void main(){
  float k = clamp(vv, 0.0, 1.0);
  vec3 col = k < 0.5 ? mix(uC[0], uC[1], k * 2.0) : mix(uC[1], uC[2], (k - 0.5) * 2.0);
  o = vec4(col, uA * 0.52);
}`;

export default {
  id: "clifford-attractor",
  name: "bg.scene.clifford-attractor",
  params: { a: -1.4, b: 1.6, c: 1.0, d: 0.7 },
  _res: null,

  init(gl, ctx, st) {
    this.dispose(gl, ctx);
    if (!gl) return;
    const prog = ctx.prog(VS, FS);
    const count = ctx.quality >= 3 ? 140000 : ctx.quality === 2 ? 90000 : 45000;
    const pts = new Float32Array(count * 2), vel = new Float32Array(count);
    const { a, b, c, d } = { a: -1.4, b: 1.6, c: 1.0, d: 0.7, ...st.params };
    let x = (ctx.rand() - 0.5) * 0.4, y = (ctx.rand() - 0.5) * 0.4;
    for (let i = 0; i < 64; i++) {
      const nx = Math.sin(a * y) + c * Math.cos(a * x), ny = Math.sin(b * x) + d * Math.cos(b * y);
      x = nx; y = ny;
    }
    for (let i = 0; i < count; i++) {
      const nx = Math.sin(a * y) + c * Math.cos(a * x), ny = Math.sin(b * x) + d * Math.cos(b * y);
      vel[i] = Math.min(1, Math.hypot(nx - x, ny - y) * 0.4);
      x = nx; y = ny;
      pts[i * 2] = x * 0.52; pts[i * 2 + 1] = y * 0.52;
    }
    const vao = ctx.vao(); gl.bindVertexArray(vao);
    const pBuf = ctx.buf(pts); const lp = gl.getAttribLocation(prog, "p");
    if (lp >= 0) { gl.enableVertexAttribArray(lp); gl.vertexAttribPointer(lp, 2, gl.FLOAT, false, 0, 0); }
    const vBuf = ctx.buf(vel); const lv = gl.getAttribLocation(prog, "v");
    if (lv >= 0) { gl.enableVertexAttribArray(lv); gl.vertexAttribPointer(lv, 1, gl.FLOAT, false, 0, 0); }
    gl.bindVertexArray(null);
    this._res = { prog, vao, pBuf, vBuf, count, asp: 16 / 9, rot: 0, m: 0, px: 0, py: 0, pulse: 0 };
  },

  resize(w, h) { if (this._res) this._res.asp = Math.max(0.2, w / Math.max(1, h)); },

  update(t, _dt, inp, st) {
    if (!this._res) return;
    this._res.rot = (st.autoRotate ? t * 0.08 : 0) + inp.scrollY * 0.0003;
    this._res.m = st.morph * (0.5 + 0.5 * Math.sin(t * 0.35));
    this._res.px = inp.active ? inp.px : 0; this._res.py = inp.active ? inp.py : 0;
    this._res.pulse = inp.pulse + inp.keyPulse * 0.4;
  },

  render(gl, st, ctx) {
    const r = this._res; if (!gl || !r) return;
    gl.disable(gl.DEPTH_TEST); gl.useProgram(r.prog); gl.bindVertexArray(r.vao);
    gl.uniform1f(gl.getUniformLocation(r.prog, "uMorph"), r.m);
    gl.uniform2f(gl.getUniformLocation(r.prog, "uPtr"), r.px, r.py);
    gl.uniform1f(gl.getUniformLocation(r.prog, "uPulse"), r.pulse);
    gl.uniform1f(gl.getUniformLocation(r.prog, "uAsp"), r.asp);
    gl.uniform1f(gl.getUniformLocation(r.prog, "uRot"), r.rot);
    gl.uniform3fv(gl.getUniformLocation(r.prog, "uC"), new Float32Array(ctx.palette.stops.flat()));
    gl.uniform1f(gl.getUniformLocation(r.prog, "uA"), st.opacity);
    gl.drawArrays(gl.POINTS, 0, r.count);
    gl.bindVertexArray(null);
  },

  render2D(c, w, h, t, _inp, st, ctx) {
    const col = ctx.palette.stops[1].map((v) => Math.round(v * 255));
    c.fillStyle = `rgba(${col[0]},${col[1]},${col[2]},0.45)`;
    const { a, b, c: kc, d } = { a: -1.4, b: 1.6, c: 1.0, d: 0.7, ...st.params };
    let x = 0.1, y = 0.1, sx = Math.min(w, h) * 0.22;
    for (let i = 0; i < 4000; i++) {
      const nx = Math.sin((a + Math.sin(t) * 0.05) * y) + kc * Math.cos(a * x);
      const ny = Math.sin(b * x) + d * Math.cos(b * y);
      x = nx; y = ny;
      c.fillRect(w * 0.5 + x * sx, h * 0.5 + y * sx, 1.4, 1.4);
    }
  },

  dispose(_gl, ctx) {
    if (!this._res) return;
    for (const k of ["prog", "vao", "pBuf", "vBuf"]) ctx?.del?.(this._res[k]);
    this._res = null;
  },
};
