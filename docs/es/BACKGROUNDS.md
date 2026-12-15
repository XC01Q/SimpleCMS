[English](../en/BACKGROUNDS.md) | [Русский](../ru/BACKGROUNDS.md) | [Français](../fr/BACKGROUNDS.md) | [Español](../es/BACKGROUNDS.md) | [Deutsch](../de/BACKGROUNDS.md) | [Українська](../uk/BACKGROUNDS.md) | [日本語](../ja/BACKGROUNDS.md)

# Motor de fondos y escenas matemáticas

SimpleCMS v2.0.0 incorpora un motor matemático WebGL2 modular escrito en módulos ES nativos sin dependencias bajo `web/static/js/bg/`.

## 1. Arquitectura y carga diferida

El diseño HTML carga únicamente `web/static/js/background.js` (`<= 4 KB`) cuando el módulo `background` está activo. En modo `static` u `off`, el núcleo y las escenas **nunca se descargan**.

| Componente | Ruta | Presupuesto | Función |
| :--- | :--- | :--- | :--- |
| Cargador | `web/static/js/background.js` | `<= 4 KB` | Resuelve `localStorage`, `#bg=`, ajustes y protecciones; carga `core.js` solo en `scene`/`rotate` |
| Núcleo WebGL2 | `web/static/js/bg/core.js` | `<= 10 KB` | Contexto WebGL2, seguimiento de recursos GPU, transición de paletas, `dispose()` sin fugas |
| Postproceso y exportación | `web/static/js/bg/post.js` | Incluido en `bg/` | Bloom FBO opcional a media resolución y exportación PNG `1080p`/`1440p`/`4K` |
| Entrada y matemáticas | `web/static/js/bg/input.js`, `math.js` | Incluido en `bg/` | Puntero/táctil, desplazamiento, pulsos de teclado, acelerómetro opcional, PRNG |
| Panel HUD | `web/static/js/bg/panel.js` | `<= 8 KB` | Popover `[BG]` cargado bajo demanda y copia de enlaces |
| Manifiesto y escenas | `web/static/js/bg/scenes.json`, `scenes/*.js` | `<= 6 KB` c/u | Registro de escenas y shaders WebGL2 + Canvas 2D |

Todos los scripts cumplen la CSP estricta `script-src 'self'` sin `eval`, sin scripts inline y sin texto dibujado dentro de `<canvas>`.

## 2. Modos, respaldos y control de rendimiento

Modos disponibles según el perfil (`minimal` omite `background`; `blog`/`community` usan `static`; `full` usa `scene`):

- `scene`: renderiza una escena matemática fija.
- `rotate`: rota entre `background_allowed_scenes` cada `background_rotate_interval_sec` segundos.
- `static`: muestra el fondo CSS ligero sin descargar WebGL2.
- `off`: desactiva por completo la capa de fondo.

Respaldo y límites adaptativos:

1. Activa `static` automáticamente con `prefers-reduced-motion: reduce`, `navigator.connection.saveData === true` o `navigator.hardwareConcurrency <= 2`.
2. Cadena de degradación `webgl2 -> canvas2d -> static -> off` con manejo seguro de `webglcontextlost`/`webglcontextrestored`.
3. Límite de 60 FPS en escritorio (`30 FPS` en móvil), DPR limitado (`<= 1.5` o `<= 1.0`), pausa con `document.hidden`/`blur`/`IntersectionObserver`, y reducción de densidad ante caídas de FPS.
4. En la administración la clase `.bg-quiet` atenúa el fondo para mantener contraste `WCAG AA`.
5. **Recomendaciones de rendimiento:** las escenas de geometría y atractores (`pcb-growth`, `rose-spirograph`, `lorenz`, `aizawa`, `clifford-attractor`, `de-jong`, `torus-knot`, `superformula`, `lissajous-ribbons`, `calabi-yau`, `flow-field`) consumen menos fillrate; los shaders de pantalla completa (`domain-coloring`, `mandelbrot-julia`, `wave-interference`) escalan su densidad automáticamente mediante el control adaptativo de DPR.

## 3. Escenas matemáticas integradas

Cada escena en `web/static/js/bg/scenes/` ofrece 3 preajustes en `scenes.json`:

| ID de escena | Matemáticas | Preajustes (`scenes.json`) |
| :--- | :--- | :--- |
| `calabi-yau` | Proyección de variedad compleja $(z_1^n + z_2^n = 1)$ sobre hojas de Riemann | `quintic`, `cubic-wire`, `sextic-lattice` |
| `clifford-attractor` | Atractor extraño trigonométrico 2D proyectado en cinta 3D | `filament`, `nebula`, `crest` |
| `lorenz` | Integración 3D RK2 de las ecuaciones convectivas de Lorenz | `classical`, `tight-orbit`, `drift-points` |
| `flow-field` | Líneas de corriente rotacionales sobre potenciales de onda multifrecuencia | `curl-stream`, `ion-mesh`, `micro-swarm` |
| `torus-knot` | Nudos tóricos 3D `(p, q)` tubulares con degradado de longitud | `trefoil`, `cinquefoil`, `solenoid` |
| `superformula` | Superfórmula esférica de Gielis con morfología continua entre formas | `star-shell`, `coral-torus`, `hyper-petal` |
| `lissajous-ribbons` | Cintas 3D de Lissajous con deriva de fase suave | `harmonic-3-2`, `braid-5-4`, `phase-weave` |
| `domain-coloring` | Coloración de función compleja por argumento y contornos de módulo | `quintic-roots`, `mobius-poles`, `essential-wave` |
| `mandelbrot-julia` | Conjunto de Julia suave con `c` en órbita y respuesta al cursor | `dendrite-orbit`, `seahorse-julia`, `douady-rabbit` |
| `wave-interference` | Interferencia de ondas circulares; los clics generan nuevas fuentes | `ripple-tank`, `standing-lattice`, `sonar-pulse` |
| `rose-spirograph` | Hipotrocoides y rosas con estela luminosa que se desvanece | `maurer-rose`, `epicycloid-bloom`, `lissajous-spiro` |
| `de-jong` | Atractor caótico de Peter de Jong coloreado según la velocidad | `silk-caustic`, `crystal-fold`, `aurora-web` |
| `aizawa` | Atractor extraño 3D de Aizawa integrado por RK2 en estela toroidal | `torus-plume`, `polar-vortex`, `halo-drift` |
| `pcb-growth` | Pistas PCB procedurales a 0°/45°/90°, nodos y paquetes de datos | `bus-matrix`, `signal-pulse`, `trace-minimal` |

## 4. Controles HUD, entrada en vivo y enlaces compartibles

- **Popover HUD (`#bg-toggle`):** modo (`scene`, `rotate`, `static`, `off`), escena, preajuste, semilla aleatoria, estilo (`surface+wireframe`, `surface`, `wireframe`, `points`), fusión (`normal`, `screen`, `add`, `overlay`, `difference`), bloom, acelerómetro y exportación PNG (`1080p`, `1440p`, `4K`).
- **Enlaces compartibles:** añada `#bg=<scene>:<seed>[:<preset>]` a la URL:

```text
#bg=lorenz:node42:classical
```

- **Entrada interactiva:** reacciona al puntero, scroll, clics e impulsos de teclado fuera de `<input>`/`<textarea>`/`[contenteditable]`.
- **Efectos de eventos (`effects.js` y `GET /api/sse/bg-events`):** aplican señales breves para módulos activos (`comments`, `reactions`, `notifications` solo al destinatario autenticado, `moderation` y micro-vibración en errores de formulario). Atenuados en administración, desactivados con `prefers-reduced-motion: reduce` y configurables en el HUD o con `background_event_effects`.
- **CLI y perfil:** ejecute `bg status`, `bg scene <id>`, `bg mode <mode>`, `bg preset <id>` o `bg seed <seed>`, y guarde en `POST /me/background` cuando `accounts` esté activo.

## 5. Cómo añadir una escena personalizada

### 5.1 Implementar el módulo de escena

Cree `web/static/js/bg/scenes/custom-harmonic.js` exportando (`init`, `resize`, `update`, `render`, `render2D`, `dispose`). Registre los recursos GPU con `ctx` y libérelos en `dispose()` para evitar fugas:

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

### 5.2 Registrar en `scenes.json` y locales

Añada la entrada en `web/static/js/bg/scenes.json`, agregue las claves `bg.scene.*` y `bg.preset.*` en los 7 archivos `web/locales/<lang>.json`, inclúyala en `background_allowed_scenes` y verifique con `make ci` que no supera `6144` bytes:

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
