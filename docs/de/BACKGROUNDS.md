[English](../en/BACKGROUNDS.md) | [Русский](../ru/BACKGROUNDS.md) | [Français](../fr/BACKGROUNDS.md) | [Español](../es/BACKGROUNDS.md) | [Deutsch](../de/BACKGROUNDS.md) | [Українська](../uk/BACKGROUNDS.md) | [日本語](../ja/BACKGROUNDS.md)

# Hintergrund-Engine & mathematische Szenen

Ab v2.0.0 nutzt SimpleCMS eine modulare mathematische WebGL2-Hintergrund-Engine aus abhängigkeitsfreien Vanilla-ES-Modulen unter `web/static/js/bg/`.

## 1. Architektur & Lazy Loading

Das HTML-Layout lädt lediglich `web/static/js/background.js` (`<= 4 KB`), sofern das Modul `background` aktiviert ist. Im Modus `static` oder `off` werden Engine-Kern und Szenendateien **nie heruntergeladen**.

| Komponente | Pfad | Budget | Aufgabe |
| :--- | :--- | :--- | :--- |
| Loader | `web/static/js/background.js` | `<= 4 KB` | Wertet `localStorage`, `#bg=`-Hash, Standardwerte und Schutzregeln aus; lädt `core.js` nur bei `scene`/`rotate` |
| WebGL2-Kern | `web/static/js/bg/core.js` | `<= 10 KB` | WebGL2-Kontext, GPU-Objekt-Tracking, Theme-Crossfade, Context-Loss-Recovery, leckfreies `dispose()` |
| Post & Export | `web/static/js/bg/post.js` | In `bg/` enthalten | Optionaler Halb-Auflösungs-FBO-Bloom und PNG-Export (`1080p`/`1440p`/`4K`) |
| Eingabe & Mathe | `web/static/js/bg/input.js`, `math.js` | In `bg/` enthalten | Maus/Touch, Scroll-Geschwindigkeit, Tastenimpulse, optionaler Beschleunigungssensor, PRNG |
| HUD-Panel | `web/static/js/bg/panel.js` | `<= 8 KB` | Per Lazy-Load geladenes `[BG]`-Popover und Teilen-Button |
| Manifest & Szenen | `web/static/js/bg/scenes.json`, `scenes/*.js` | Je `<= 6 KB` | Szenen-Manifest und prozedurale WebGL2- + Canvas-2D-Shader |

Alle Skripte erfüllen strikt CSP `script-src 'self'` ohne `eval`, ohne Inline-Skripte und ohne Textzeichnung im `<canvas>`.

## 2. Modi, Fallbacks & Performance-Schutz

Verfügbare Modi in den Presets (`minimal` ohne `background`; `blog`/`community` standardmäßig `static`; `full` standardmäßig `scene`):

- `scene`: rendert eine fest gewählte mathematische Szene.
- `rotate`: rotiert die Szenen aus `background_allowed_scenes` alle `background_rotate_interval_sec` Sekunden.
- `static`: zeigt den ressourcenschonenden CSS-Hintergrund ohne WebGL2-Downloads.
- `off`: deaktiviert die Hintergrundebene vollständig.

Automatische Fallbacks & Schutzgrenzen:

1. Erzwingt `static` bei `prefers-reduced-motion: reduce`, `navigator.connection.saveData === true` oder `navigator.hardwareConcurrency <= 2`.
2. Renderer-Kette fällt abgestuft zurück: `webgl2 -> canvas2d -> static -> off`, inklusive sauberer Behandlung von `webglcontextlost`/`webglcontextrestored`.
3. Bildrate begrenzt auf 60 FPS Desktop (`30 FPS` mobil), DPR gedeckelt (`<= 1.5` bzw. `<= 1.0`), Pause bei `document.hidden`/`blur`/`IntersectionObserver`, dynamische Geometrie-Reduktion.
4. Im Admin-Bereich reduziert `.bg-quiet` den Kontrast zugunsten von `WCAG AA`.
5. **Performance-Empfehlungen:** Geometrie- und Attraktor-Szenen (`pcb-growth`, `rose-spirograph`, `lorenz`, `aizawa`, `clifford-attractor`, `de-jong`, `torus-knot`, `superformula`, `lissajous-ribbons`, `calabi-yau`, `flow-field`) sparen Pixel-Füllrate; Vollbild-Fragment-Shader (`domain-coloring`, `mandelbrot-julia`, `wave-interference`) drosseln bei Bedarf automatisch DPR und Qualität.

## 3. Eingebaute mathematische Szenen

Jede Szene liegt in `web/static/js/bg/scenes/` und liefert 3 Presets in `scenes.json`:

| Szenen-ID | Mathematik | Presets (`scenes.json`) |
| :--- | :--- | :--- |
| `calabi-yau` | Projektion einer komplexen Mannigfaltigkeit $(z_1^n + z_2^n = 1)$ über Riemann-Flächen | `quintic`, `cubic-wire`, `sextic-lattice` |
| `clifford-attractor` | Iterativer 2D-trigonometrischer seltsamer Attraktor auf 3D-Bandfläche | `filament`, `nebula`, `crest` |
| `lorenz` | 3D-RK2-Integration des konvektiven Lorenz-Systems | `classical`, `tight-orbit`, `drift-points` |
| `flow-field` | Wirbel- und Gradienten-Stromlinien auf mehrfrequenten Wellenpotenzialen | `curl-stream`, `ion-mesh`, `micro-swarm` |
| `torus-knot` | `(p, q)`-Torusknoten als 3D-Röhrennetz mit Längengradient | `trefoil`, `cinquefoil`, `solenoid` |
| `superformula` | Gielis-Superformel 3D mit stetigem Morphing zwischen Formen | `star-shell`, `coral-torus`, `hyper-petal` |
| `lissajous-ribbons` | Harmonische 3D-Lissajous-Bänder mit Phasendrift | `harmonic-3-2`, `braid-5-4`, `phase-weave` |
| `domain-coloring` | Gebietsfärbung komplexer Funktionen nach Argument und Betragslinien | `quintic-roots`, `mobius-poles`, `essential-wave` |
| `mandelbrot-julia` | Glattes Julia-Fraktal mit kreisendem Parameter `c` und Mausreaktion | `dendrite-orbit`, `seahorse-julia`, `douady-rabbit` |
| `wave-interference` | Kreiswellen-Interferenz; Klicks erzeugen neue Wellenquellen | `ripple-tank`, `standing-lattice`, `sonar-pulse` |
| `rose-spirograph` | Hypotrochoiden und Rosenkurven mit leuchtender, abklingender Spur | `maurer-rose`, `epicycloid-bloom`, `lissajous-spiro` |
| `de-jong` | Chaotischer Peter-de-Jong-Attraktor mit geschwindigkeitsabhängiger Färbung | `silk-caustic`, `crystal-fold`, `aurora-web` |
| `aizawa` | 3D-Aizawa-Attraktor per RK2-Integration als toroidale Schleife | `torus-plume`, `polar-vortex`, `halo-drift` |
| `pcb-growth` | Prozedurale Leiterbahnen im 45°/90°-Raster samt Pads und Datenpaketen | `bus-matrix`, `signal-pulse`, `trace-minimal` |

## 4. HUD-Steuerung, Live-Eingabe & Teilen

- **HUD-Popover (`#bg-toggle`):** Modus (`scene`, `rotate`, `static`, `off`), Szene, Preset, Seed-Zufall, Darstellungsart (`surface+wireframe`, `surface`, `wireframe`, `points`), Blend-Modus (`normal`, `screen`, `add`, `overlay`, `difference`), Bloom, Sensor-Freigabe und PNG-Export (`1080p`, `1440p`, `4K`).
- **Teilbare Links:** über Fragment `#bg=<scene>:<seed>[:<preset>]`:

```text
#bg=lorenz:node42:classical
```

- **Live-Input-Hub:** reagiert auf Maus, Scrollen, Klickimpulse und Tastatur außerhalb von `<input>`/`<textarea>`/`[contenteditable]`.
- **App-Ereignis-Effekte (`effects.js` & `GET /api/sse/bg-events`):** zeigen dezente Signale für aktive Module (`comments`, `reactions`, benutzerspezifische `notifications`, `moderation` sowie leichtes Formularfehler-Zittern). Im Admin-Bereich gedämpft, bei `prefers-reduced-motion: reduce` aus und über HUD oder `background_event_effects` abschaltbar.
- **CLI & Profil:** Terminalbefehle `bg status`, `bg scene <id>`, `bg mode <mode>`, `bg preset <id>`, `bg seed <seed>` sowie Speicherung via `POST /me/background` bei aktivem `accounts`.

## 5. Eigene Szene hinzufügen

### 5.1 Szenen-Modul umsetzen

Legen Sie `web/static/js/bg/scenes/custom-harmonic.js` mit den Lifecycle-Hooks (`init`, `resize`, `update`, `render`, `render2D`, `dispose`) an. GPU-Objekte über `ctx` erzeugen und in `dispose()` vollständig freigeben:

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

### 5.2 In `scenes.json` & Sprachdateien eintragen

Eintrag in `web/static/js/bg/scenes.json` ergänzen, `bg.scene.*` und `bg.preset.*` in alle 7 `web/locales/<lang>.json` aufnehmen, die ID zu `background_allowed_scenes` hinzufügen und per `make ci` das Budget `<= 6144` Byte prüfen:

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
