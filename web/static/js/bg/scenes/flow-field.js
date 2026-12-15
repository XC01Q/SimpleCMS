const VS = `#version 300 es
in vec2 p; out float vAge;
uniform vec2 uPtr; uniform float uPulse; uniform float uA;
void main(){ gl_Position = vec4(p, 0.0, 1.0); gl_PointSize = 2.0; vAge = clamp(0.4 + length(p - uPtr) * 0.35 + uPulse * 0.2, 0.0, 1.0); }`;
const FS = `#version 300 es
precision mediump float; in float vAge;
uniform vec3 uC[4]; uniform float uA; out vec4 o;
void main(){
  vec3 col = mix(uC[0], uC[1], vAge);
  o = vec4(col, uA * 0.72);
}`;

function curlAt(x, y, t, scale, turb) {
  const e = 0.01;
  const pot = (px, py) => Math.sin(px * scale + t * 0.45) * Math.cos(py * scale - t * 0.35) + turb * 0.5 * Math.sin((px + py) * scale * 1.7 + t * 0.6);
  const dpdx = (pot(x + e, y) - pot(x - e, y)) / (2 * e);
  const dpdy = (pot(x, y + e) - pot(x, y - e)) / (2 * e);
  return [dpdy, -dpdx];
}

export default {
  id: "flow-field",
  name: "bg.scene.flow-field",
  params: { scale: 2.2, turb: 0.65 },
  _res: null,

  init(gl, ctx, st) {
    this.dispose(gl, ctx);
    const n = ctx.quality >= 3 ? 1600 : ctx.quality === 2 ? 1000 : 500;
    const pts = new Float32Array(n * 2), lines = new Float32Array(n * 4);
    for (let i = 0; i < n; i++) {
      const x = ctx.rand() * 2 - 1, y = ctx.rand() * 2 - 1;
      pts[i * 2] = x; pts[i * 2 + 1] = y;
      lines[i * 4] = x; lines[i * 4 + 1] = y; lines[i * 4 + 2] = x; lines[i * 4 + 3] = y;
    }
    if (!gl) { this._res = { n, pts, lines }; return; }
    const prog = ctx.prog(VS, FS), vao = ctx.vao();
    gl.bindVertexArray(vao);
    const lBuf = ctx.buf(lines, gl.DYNAMIC_DRAW);
    const lp = gl.getAttribLocation(prog, "p");
    if (lp >= 0) { gl.enableVertexAttribArray(lp); gl.vertexAttribPointer(lp, 2, gl.FLOAT, false, 0, 0); }
    gl.bindVertexArray(null);
    this._res = { prog, vao, lBuf, n, pts, lines, scale: st.params.scale || 2.2, turb: st.params.turb || 0.65 };
  },

  resize() {},

  update(t, dt, inp, st) {
    const r = this._res; if (!r) return;
    const sc = (st.params.scale || 2.2) + st.morph * 0.8, tb = st.params.turb || 0.65;
    const step = dt * 0.26 * (1 + inp.keyPulse * 0.6);
    for (let i = 0; i < r.n; i++) {
      let x = r.pts[i * 2], y = r.pts[i * 2 + 1];
      const [vx, vy] = curlAt(x, y, t, sc, tb);
      let nx = x + vx * step, ny = y + vy * step + inp.scrollDelta * -0.0005;
      if (inp.active) {
        const dx = nx - inp.px, dy = ny - inp.py, d2 = dx * dx + dy * dy;
        if (d2 < 0.14 && d2 > 0.0001) { const k = (0.14 - d2) * (inp.pulse > 0 ? 0.5 : 0.15); nx += dx * k; ny += dy * k; }
      }
      if (nx < -1.05 || nx > 1.05 || ny < -1.05 || ny > 1.05) {
        nx = ((Math.sin(i * 12.9898 + t) * 43758.5453) % 1) * 2 - 1;
        ny = ((Math.cos(i * 78.233 + t) * 24634.6345) % 1) * 2 - 1;
        if (nx > 1 || nx < -1) nx = (nx % 1);
        if (ny > 1 || ny < -1) ny = (ny % 1);
        x = nx; y = ny;
      }
      r.pts[i * 2] = nx; r.pts[i * 2 + 1] = ny;
      r.lines[i * 4] = x; r.lines[i * 4 + 1] = y;
      r.lines[i * 4 + 2] = nx; r.lines[i * 4 + 3] = ny;
    }
  },

  render(gl, st, ctx) {
    const r = this._res; if (!gl || !r) return;
    gl.disable(gl.DEPTH_TEST); gl.useProgram(r.prog); gl.bindVertexArray(r.vao);
    gl.bindBuffer(gl.ARRAY_BUFFER, r.lBuf);
    gl.bufferSubData(gl.ARRAY_BUFFER, 0, r.lines);
    gl.uniform2f(gl.getUniformLocation(r.prog, "uPtr"), 0, 0);
    gl.uniform1f(gl.getUniformLocation(r.prog, "uPulse"), 0);
    gl.uniform3fv(gl.getUniformLocation(r.prog, "uC"), new Float32Array(ctx.palette.stops.flat()));
    gl.uniform1f(gl.getUniformLocation(r.prog, "uA"), st.opacity);
    gl.drawArrays(st.renderMode === "points" ? gl.POINTS : gl.LINES, 0, r.n * 2);
    gl.bindVertexArray(null);
  },

  render2D(c, w, h, _t, _inp, st, ctx) {
    const r = this._res; if (!r) return;
    const col = ctx.palette.stops[0].map((v) => Math.round(v * 255));
    c.strokeStyle = `rgba(${col[0]},${col[1]},${col[2]},0.55)`;
    c.lineWidth = 1.2;
    c.beginPath();
    for (let i = 0; i < Math.min(r.n, 600); i++) {
      c.moveTo((r.lines[i * 4] * 0.5 + 0.5) * w, (0.5 - r.lines[i * 4 + 1] * 0.5) * h);
      c.lineTo((r.lines[i * 4 + 2] * 0.5 + 0.5) * w, (0.5 - r.lines[i * 4 + 3] * 0.5) * h);
    }
    c.stroke();
  },

  dispose(_gl, ctx) {
    if (!this._res) return;
    for (const k of ["prog", "vao", "lBuf"]) ctx?.del?.(this._res[k]);
    this._res = null;
  },
};
