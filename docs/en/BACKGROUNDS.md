[English](../en/BACKGROUNDS.md) | [Русский](../ru/BACKGROUNDS.md) | [Français](../fr/BACKGROUNDS.md) | [Español](../es/BACKGROUNDS.md) | [Deutsch](../de/BACKGROUNDS.md) | [Українська](../uk/BACKGROUNDS.md) | [日本語](../ja/BACKGROUNDS.md)

# Background Engine & Mathematical Scenes

SimpleCMS v2.0.0 replaces static backdrop effects with a modular WebGL2 mathematical background engine built in zero-dependency vanilla ES modules under `web/static/js/bg/`.

## 1. Architecture & Lazy Loading

The HTML layout loads only `web/static/js/background.js` (`<= 4 KB`) on pages where the `background` module is enabled. When the resolved mode is `static` or `off`, the engine core and scene files are **never downloaded**.

| Component | Path | Budget | Role |
| :--- | :--- | :--- | :--- |
| Loader | `web/static/js/background.js` | `<= 4 KB` | Resolves `localStorage`, `#bg=` hash, server defaults, and guardrails; loads `core.js` only in `scene`/`rotate` |
| WebGL2 Core | `web/static/js/bg/core.js` | `<= 10 KB` | WebGL2 context, shader/VAO/VBO resource tracker, theme palette crossfade, context loss recovery, zero-leak `dispose()` |
| Post & Export | `web/static/js/bg/post.js` | Included in `bg/` | Optional half-resolution FBO bloom and `1080p`/`1440p`/`4K` PNG export |
| Input & Math | `web/static/js/bg/input.js`, `math.js` | Included in `bg/` | Pointer/touch, scroll velocity, keystroke impulse, optional accelerometer, deterministic PRNG |
| HUD Panel | `web/static/js/bg/panel.js` | `<= 8 KB` | Lazy-loaded `[BG]` popover controls and share-link copy |
| Manifest & Scenes | `web/static/js/bg/scenes.json`, `scenes/*.js` | `<= 6 KB` each | Scene registry and procedural WebGL2 + Canvas 2D shaders |

All scripts conform strictly to CSP `script-src 'self'` with zero `eval`, zero inline `<script>` tags, and zero text rendered onto `<canvas>`.

## 2. Modes, Fallbacks & Performance Guardrails

Supported background modes across presets (`minimal` omits `background`; `blog`/`community` default to `static`; `full` defaults to `scene`):

- `scene`: renders a pinned procedural mathematical scene.
- `rotate`: cycles through `background_allowed_scenes` every `background_rotate_interval_sec` seconds.
- `static`: renders the lightweight CSS gradient/grid backdrop with zero WebGL2 downloads.
- `off`: disables the background layer completely.

Runtime fallback and adaptive performance guardrails:

1. Automatic environment checks force `static` when `prefers-reduced-motion: reduce`, `navigator.connection.saveData === true`, or `navigator.hardwareConcurrency <= 2`.
2. Renderer chain degrades automatically: `webgl2 -> canvas2d -> static -> off`, handling `webglcontextlost` and `webglcontextrestored` without leaks.
3. Frame timing caps at 60 FPS on desktop (`30 FPS` on touch/mobile), clamps DPR (`<= 1.5`, or `<= 1.0` on lower cores), pauses via `document.hidden` / `blur` / `IntersectionObserver`, and reduces geometry density when frame time exceeds budget.
4. Admin routes apply `.bg-quiet` CSS opacity attenuation to protect text contrast (`WCAG AA`).
5. **Performance recommendations:** geometry/attractor scenes (`pcb-growth`, `rose-spirograph`, `lorenz`, `aizawa`, `clifford-attractor`, `de-jong`, `torus-knot`, `superformula`, `lissajous-ribbons`, `calabi-yau`, `flow-field`) are lightest on fillrate; fullscreen fragment-shader scenes (`domain-coloring`, `mandelbrot-julia`, `wave-interference`) use higher per-pixel ALU and automatically scale resolution via adaptive DPR/quality guardrails.

## 3. Built-In Mathematical Scenes

Each built-in scene lives in `web/static/js/bg/scenes/` and ships 3 selectable parameter presets in `scenes.json`:

| Scene ID | Mathematics | Presets (`scenes.json`) |
| :--- | :--- | :--- |
| `calabi-yau` | Complex manifold projection $(z_1^n + z_2^n = 1)$ across Riemann sheets | `quintic`, `cubic-wire`, `sextic-lattice` |
| `clifford-attractor` | Iterative 2D trigonometric strange attractor wrapped onto a ribbon manifold | `filament`, `nebula`, `crest` |
| `lorenz` | 3D Runge-Kutta RK2 integration of Lorenz convective equations | `classical`, `tight-orbit`, `drift-points` |
| `flow-field` | Curl/gradient streamline advection across multi-frequency wave potentials | `curl-stream`, `ion-mesh`, `micro-swarm` |
| `torus-knot` | `(p, q)` tubular 3D torus knot mesh with length-parameter gradient | `trefoil`, `cinquefoil`, `solenoid` |
| `superformula` | Gielis 3D spherical superformula morphing smoothly between radial shapes | `star-shell`, `coral-torus`, `hyper-petal` |
| `lissajous-ribbons` | Harmonic 3D Lissajous ribbon strips with smooth phase drift | `harmonic-3-2`, `braid-5-4`, `phase-weave` |
| `domain-coloring` | Complex function coloring by phase argument and modulus contour rings | `quintic-roots`, `mobius-poles`, `essential-wave` |
| `mandelbrot-julia` | Smooth escape-time Julia set orbiting cardioid + cursor perturbation | `dendrite-orbit`, `seahorse-julia`, `douady-rabbit` |
| `wave-interference` | Multi-source circular wave interference; click spawns new ripples | `ripple-tank`, `standing-lattice`, `sonar-pulse` |
| `rose-spirograph` | Hypotrochoids and rhodonea roses drawn with fading glowing phase trails | `maurer-rose`, `epicycloid-bloom`, `lissajous-spiro` |
| `de-jong` | Peter de Jong trigonometric chaotic attractor with velocity tinting | `silk-caustic`, `crystal-fold`, `aurora-web` |
| `aizawa` | 3D Aizawa strange attractor integrated via RK2 into a toroidal plume | `torus-plume`, `polar-vortex`, `halo-drift` |
| `pcb-growth` | Procedural orthogonal/45-degree PCB traces, pads, and data packets | `bus-matrix`, `signal-pulse`, `trace-minimal` |

## 4. HUD Controls, Live Input & Sharing

- **HUD Popover (`#bg-toggle`):** switches mode (`scene`, `rotate`, `static`, `off`), scene, preset, seed randomization, render style (`surface+wireframe`, `surface`, `wireframe`, `points`), blend mode (`normal`, `screen`, `add`, `overlay`, `difference`), bloom toggle, accelerometer opt-in, and PNG export (`1080p`, `1440p`, `4K`).
- **Shareable URLs:** append a fragment hash `#bg=<scene>:<seed>[:<preset>]` to override the initial scene deterministically:

```text
#bg=lorenz:node42:classical
```

- **Live Input Hub:** responds to pointer coordinates, scroll speed, click ripples, and typing bursts outside `<input>`/`<textarea>`/`[contenteditable]` editors.
- **Application Event Effects (`effects.js` & `GET /api/sse/bg-events`):** optionally bridges enabled modules (`comments` flash, `reactions` color burst, `notifications` corner pulse targeted strictly to the authenticated recipient, `moderation` publish shimmer, and form validation micro-shake). Automatically attenuates on admin routes, skips disabled modules cleanly without errors, disables under `prefers-reduced-motion: reduce`, and toggles via HUD or `background_event_effects`.
- **CLI & Profile Persistence:** run `bg status`, `bg scene <id>`, `bg mode <mode>`, `bg preset <id>`, or `bg seed <seed>` in the terminal HUD, or save preferences server-side via `POST /me/background` when `accounts` is enabled.

## 5. How to Add a Custom Scene

### 5.1 Implement the Scene Module

Create `web/static/js/bg/scenes/custom-harmonic.js` exporting the scene object with WebGL2 lifecycle hooks (`init`, `resize`, `update`, `render`, `render2D`, `dispose`). Always register GPU buffers/VAOs/programs via `ctx` helpers and release them in `dispose()` so zero GL objects leak on scene swaps:

```js
const VS = `#version 300 es
in vec3 p;
uniform mat4 uMVP;
void main() {
  gl_Position = uMVP * vec4(p, 1.0);
  gl_PointSize = 2.0;
}`;

const FS = `#version 300 es
precision mediump float;
uniform vec3 uC[4];
uniform float uA;
out vec4 o;
void main() {
  o = vec4(uC[1], uA);
}`;

export default {
  id: "custom-harmonic",
  name: "bg.scene.custom_harmonic",
  params: { p: 3, q: 5 },
  _res: null,

  init(gl, ctx, st) {
    this.dispose(gl, ctx);
    if (!gl) return;
    const prog = ctx.prog(VS, FS);
    const steps = ctx.quality >= 3 ? 1200 : 600;
    const pts = new Float32Array(steps * 3);
    const pK = Number(st.params?.p ?? 3);
    const qK = Number(st.params?.q ?? 5);
    for (let i = 0; i < steps; i++) {
      const a = (i / steps) * Math.PI * 2;
      const r = 0.72 + 0.28 * Math.cos(qK * a);
      pts[i * 3] = r * Math.cos(pK * a);
      pts[i * 3 + 1] = r * Math.sin(pK * a);
      pts[i * 3 + 2] = 0.28 * Math.sin(qK * a);
    }
    const vao = ctx.vao();
    gl.bindVertexArray(vao);
    const pBuf = ctx.buf(pts);
    const loc = gl.getAttribLocation(prog, "p");
    if (loc >= 0) { gl.enableVertexAttribArray(loc); gl.vertexAttribPointer(loc, 3, gl.FLOAT, false, 0, 0); }
    gl.bindVertexArray(null);
    this._res = { prog, pBuf, vao, steps, asp: 16 / 9, phase: 0 };
  },

  resize(w, h) { if (this._res) this._res.asp = Math.max(0.2, w / Math.max(1, h)); },
  update(t) { if (this._res) this._res.phase = t * 0.25; },

  render(gl, st, ctx) {
    const r = this._res;
    if (!r) return;
    const mvp = ctx.mat4.mul(ctx.mat4.persp(0.9, r.asp, 0.1, 20), ctx.mat4.rotXY(0.3, r.phase, 2.8));
    gl.useProgram(r.prog);
    gl.bindVertexArray(r.vao);
    gl.uniformMatrix4fv(gl.getUniformLocation(r.prog, "uMVP"), false, mvp);
    gl.uniform3fv(gl.getUniformLocation(r.prog, "uC"), new Float32Array(ctx.palette.stops.flat()));
    gl.uniform1f(gl.getUniformLocation(r.prog, "uA"), st.opacity);
    gl.drawArrays(st.renderMode === "points" ? gl.POINTS : gl.LINE_LOOP, 0, r.steps);
    gl.bindVertexArray(null);
  },

  render2D(c, w, h, t, _inp, st, ctx) {
    const col = ctx.palette.stops[1].map((v) => Math.round(v * 255));
    c.strokeStyle = `rgba(${col[0]},${col[1]},${col[2]},0.55)`;
    c.beginPath();
    for (let i = 0; i <= 240; i++) {
      const a = (i / 240) * Math.PI * 2 + t * 0.2;
      const x = w * 0.5 + Math.cos(a * 3) * (w * 0.22);
      const y = h * 0.5 + Math.sin(a * 5) * (h * 0.22);
      if (i === 0) c.moveTo(x, y); else c.lineTo(x, y);
    }
    c.stroke();
  },

  dispose(_gl, ctx) {
    if (!this._res) return;
    for (const k of ["prog", "vao", "pBuf"]) ctx?.del?.(this._res[k]);
    this._res = null;
  },
};
```

### 5.2 Register in `scenes.json` and Locales

Add your scene entry to `web/static/js/bg/scenes.json`, add its `bg.scene.*` / `bg.preset.*` keys to all 7 `web/locales/<lang>.json` files, include it in `background_allowed_scenes`, and verify with `make ci` that file size remains `<= 6144` bytes:

```json
{
  "id": "custom-harmonic",
  "nameKey": "bg.scene.custom_harmonic",
  "file": "custom-harmonic.js",
  "presets": [
    { "id": "trefoil", "labelKey": "bg.preset.trefoil", "params": { "p": 2, "q": 3 } },
    { "id": "cinquefoil", "labelKey": "bg.preset.cinquefoil", "params": { "p": 3, "q": 5 } },
    { "id": "orbital", "labelKey": "bg.preset.orbital", "params": { "p": 5, "q": 7 } }
  ]
}
```
