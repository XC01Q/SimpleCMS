const VS = `#version 300 es
in vec3 p; in float f; out float vf;
uniform mat4 uMVP; uniform float uMorph; uniform float uPhase;
void main(){
  vec3 pos = p + vec3(sin(f * 12.0 + uPhase), cos(f * 9.0 + uPhase), 0.0) * (uMorph * 0.08);
  gl_Position = uMVP * vec4(pos, 1.0);
  gl_PointSize = 2.0;
  vf = fract(f - uPhase * 0.08);
}`;
const FS = `#version 300 es
precision mediump float; in float vf;
uniform vec3 uC[4]; uniform float uA; out vec4 o;
void main(){
  float k = clamp(vf, 0.0, 1.0);
  vec3 col = k < 0.35 ? mix(uC[0], uC[1], k / 0.35) : mix(uC[1], uC[2], (k - 0.35) / 0.65);
  float trail = 0.25 + 0.75 * smoothstep(0.0, 1.0, k);
  o = vec4(col, uA * trail);
}`;

export default {
  id: "lorenz",
  name: "bg.scene.lorenz",
  params: { sigma: 10, rho: 28, beta: 2.667 },
  _res: null,

  init(gl, ctx, st) {
    this.dispose(gl, ctx);
    if (!gl) return;
    const prog = ctx.prog(VS, FS);
    const steps = ctx.quality >= 3 ? 6500 : ctx.quality === 2 ? 4000 : 2200;
    const { sigma, rho, beta } = { sigma: 10, rho: 28, beta: 2.667, ...st.params };
    const pts = new Float32Array(steps * 3), frac = new Float32Array(steps);
    let x = 0.1 + (ctx.rand() - 0.5) * 0.2, y = 0, z = 0;
    const dt = 0.0065;
    for (let i = 0; i < 400; i++) {
      x += sigma * (y - x) * dt; y += (x * (rho - z) - y) * dt; z += (x * y - beta * z) * dt;
    }
    for (let i = 0; i < steps; i++) {
      const dx1 = sigma * (y - x), dy1 = x * (rho - z) - y, dz1 = x * y - beta * z;
      const mx = x + dx1 * dt * 0.5, my = y + dy1 * dt * 0.5, mz = z + dz1 * dt * 0.5;
      x += sigma * (my - mx) * dt; y += (mx * (rho - mz) - my) * dt; z += (mx * my - beta * mz) * dt;
      pts[i * 3] = x * 0.055; pts[i * 3 + 1] = (z - 25) * 0.055; pts[i * 3 + 2] = y * 0.055;
      frac[i] = i / steps;
    }
    const vao = ctx.vao(); gl.bindVertexArray(vao);
    const pBuf = ctx.buf(pts); const lp = gl.getAttribLocation(prog, "p");
    if (lp >= 0) { gl.enableVertexAttribArray(lp); gl.vertexAttribPointer(lp, 3, gl.FLOAT, false, 0, 0); }
    const fBuf = ctx.buf(frac); const lf = gl.getAttribLocation(prog, "f");
    if (lf >= 0) { gl.enableVertexAttribArray(lf); gl.vertexAttribPointer(lf, 1, gl.FLOAT, false, 0, 0); }
    gl.bindVertexArray(null);
    this._res = { prog, vao, pBuf, fBuf, steps, asp: 16 / 9, rx: 0.25, ry: 0, phase: 0 };
  },

  resize(w, h) { if (this._res) this._res.asp = Math.max(0.2, w / Math.max(1, h)); },

  update(t, _dt, inp, st) {
    if (!this._res) return;
    this._res.ry = (st.autoRotate ? t * 0.22 : 0.4) + (inp.active ? inp.px * 0.4 : 0) + inp.ax * 0.35;
    this._res.rx = 0.2 + (inp.active ? inp.py * 0.25 : 0) + inp.scrollY * 0.0004;
    this._res.phase = t * 1.4 + inp.pulse * 2.0 + inp.keyPulse * 0.6;
  },

  render(gl, st, ctx) {
    const r = this._res; if (!gl || !r) return;
    const mvp = ctx.mat4.mul(ctx.mat4.persp(0.85, r.asp, 0.1, 20), ctx.mat4.rotXY(r.rx, r.ry, 3.3));
    gl.enable(gl.DEPTH_TEST); gl.useProgram(r.prog); gl.bindVertexArray(r.vao);
    gl.uniformMatrix4fv(gl.getUniformLocation(r.prog, "uMVP"), false, mvp);
    gl.uniform1f(gl.getUniformLocation(r.prog, "uMorph"), st.morph);
    gl.uniform1f(gl.getUniformLocation(r.prog, "uPhase"), r.phase);
    gl.uniform3fv(gl.getUniformLocation(r.prog, "uC"), new Float32Array(ctx.palette.stops.flat()));
    gl.uniform1f(gl.getUniformLocation(r.prog, "uA"), st.opacity);
    const prim = st.renderMode === "points" ? gl.POINTS : gl.LINE_STRIP;
    gl.drawArrays(prim, 0, r.steps);
    gl.bindVertexArray(null);
  },

  render2D(c, w, h, t, _inp, st, ctx) {
    const col = ctx.palette.stops[0].map((v) => Math.round(v * 255));
    c.strokeStyle = `rgba(${col[0]},${col[1]},${col[2]},0.55)`;
    c.lineWidth = 1.3;
    const { sigma, rho, beta } = { sigma: 10, rho: 28, beta: 2.667, ...st.params };
    let x = 0.2, y = 0, z = 0, dt = 0.008;
    c.beginPath();
    for (let i = 0; i < 1600; i++) {
      x += sigma * (y - x) * dt; y += (x * (rho - z) - y) * dt; z += (x * y - beta * z) * dt;
      const px = w * 0.5 + (x * Math.cos(t * 0.2) - y * Math.sin(t * 0.2)) * (Math.min(w, h) * 0.015);
      const py = h * 0.5 - (z - 25) * (Math.min(w, h) * 0.014);
      if (i === 0) c.moveTo(px, py); else c.lineTo(px, py);
    }
    c.stroke();
  },

  dispose(_gl, ctx) {
    if (!this._res) return;
    for (const k of ["prog", "vao", "pBuf", "fBuf"]) ctx?.del?.(this._res[k]);
    this._res = null;
  },
};
