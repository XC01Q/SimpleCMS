const VS = `#version 300 es
in vec2 p; out float vAge;
void main(){ gl_Position = vec4(p, 0.0, 1.0); gl_PointSize = 2.0; vAge = clamp(0.4 + length(p) * 0.35, 0.0, 1.0); }`;
const FS = `#version 300 es
precision mediump float; in float vAge;
uniform vec3 uC[4]; uniform float uA; out vec4 o;
void main(){
  vec3 col = mix(uC[0], uC[1], vAge);
  o = vec4(col, uA * 0.72);
}`;

function fracPos(v) {
  const f = v - Math.floor(v);
  return f * 2 - 1;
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
    this._res = { prog, vao, lBuf, u: ctx.ul(gl, prog, ["uC", "uA"]), n, pts, lines, scale: st.params.scale || 2.2, turb: st.params.turb || 0.65 };
  },

  resize() {},

  update(t, dt, inp, st) {
    const r = this._res; if (!r) return;
    const sc = (st.params.scale || 2.2) + st.morph * 0.8;
    const tb = (st.params.turb || 0.65) * 0.5 * 1.7 * sc;
    const tA = t * 0.45, tB = -t * 0.35, tC = t * 0.6;
    const step = dt * 0.26 * (1 + inp.keyPulse * 0.6);
    const scr = inp.scrollDelta * -0.0005;
    const active = inp.active, px = inp.px, py = inp.py, pulseK = inp.pulse > 0 ? 0.5 : 0.15;
    const pts = r.pts, lines = r.lines, n = r.n;

    // Inline analytical curl of pot(x,y) = sin(sc*x+tA)*cos(sc*y+tB) + 0.5*turb*sin(1.7*sc*(x+y)+tC)
    for (let i = 0; i < n; i++) {
      const i2 = i * 2, i4 = i * 4;
      let x = pts[i2], y = pts[i2 + 1];
      const ax = x * sc + tA, ay = y * sc + tB, ab = (x + y) * sc * 1.7 + tC;
      const cab = Math.cos(ab) * tb;
      const dpdx = Math.cos(ax) * sc * Math.cos(ay) + cab;
      const dpdy = -Math.sin(ax) * Math.sin(ay) * sc + cab;
      let nx = x + dpdy * step, ny = y - dpdx * step + scr;
      if (active) {
        const dx = nx - px, dy = ny - py, d2 = dx * dx + dy * dy;
        if (d2 < 0.14 && d2 > 0.0001) { const k = (0.14 - d2) * pulseK; nx += dx * k; ny += dy * k; }
      }
      if (nx < -1.05 || nx > 1.05 || ny < -1.05 || ny > 1.05) {
        nx = fracPos(Math.sin(i * 12.9898 + t) * 43758.5453);
        ny = fracPos(Math.cos(i * 78.233 + t) * 24634.6345);
        x = nx; y = ny;
      }
      pts[i2] = nx; pts[i2 + 1] = ny;
      lines[i4] = x; lines[i4 + 1] = y;
      lines[i4 + 2] = nx; lines[i4 + 3] = ny;
    }
  },

  render(gl, st, ctx) {
    const r = this._res; if (!gl || !r) return;
    const u = r.u;
    gl.disable(gl.DEPTH_TEST); gl.useProgram(r.prog); gl.bindVertexArray(r.vao);
    gl.bindBuffer(gl.ARRAY_BUFFER, r.lBuf);
    // Orphan buffer before upload to avoid implicit GPU-read sync stall
    gl.bufferData(gl.ARRAY_BUFFER, r.lines.byteLength, gl.DYNAMIC_DRAW);
    gl.bufferSubData(gl.ARRAY_BUFFER, 0, r.lines);
    gl.uniform3fv(u.uC, ctx.palBuf);
    gl.uniform1f(u.uA, st.opacity);
    gl.drawArrays(st.renderMode === "points" ? gl.POINTS : gl.LINES, 0, r.n * 2);
    gl.bindVertexArray(null);
  },

  render2D(c, w, h, _t, _inp, _st, ctx) {
    const r = this._res; if (!r) return;
    const s = ctx.palette.stops[0];
    c.strokeStyle = `rgba(${(s[0] * 255) | 0},${(s[1] * 255) | 0},${(s[2] * 255) | 0},0.55)`;
    c.lineWidth = 1.2;
    c.beginPath();
    const lines = r.lines, lim = Math.min(r.n, 600);
    for (let i = 0; i < lim; i++) {
      const k = i * 4;
      c.moveTo((lines[k] * 0.5 + 0.5) * w, (0.5 - lines[k + 1] * 0.5) * h);
      c.lineTo((lines[k + 2] * 0.5 + 0.5) * w, (0.5 - lines[k + 3] * 0.5) * h);
    }
    c.stroke();
  },

  dispose(_gl, ctx) {
    if (!this._res) return;
    for (const k of ["prog", "vao", "lBuf"]) ctx?.del?.(this._res[k]);
    this._res = null;
  },
};
