[English](../en/BACKGROUNDS.md) | [Русский](../ru/BACKGROUNDS.md) | [Français](../fr/BACKGROUNDS.md) | [Español](../es/BACKGROUNDS.md) | [Deutsch](../de/BACKGROUNDS.md) | [Українська](../uk/BACKGROUNDS.md) | [日本語](../ja/BACKGROUNDS.md)

# Moteur d'arrière-plan & scènes mathématiques

SimpleCMS v2.0.0 remplace les arrière-plans figés par un moteur mathématique WebGL2 modulaire en modules ES natifs sans dépendance sous `web/static/js/bg/`.

## 1. Architecture et chargement paresseux

La mise en page ne charge que `web/static/js/background.js` (`<= 4 KB`) lorsque le module `background` est actif. En mode `static` ou `off`, le cœur WebGL2 et les scènes ne sont **jamais téléchargés**.

| Composant | Chemin | Budget | Rôle |
| :--- | :--- | :--- | :--- |
| Chargeur | `web/static/js/background.js` | `<= 4 KB` | Résout `localStorage`, `#bg=`, réglages et garde-fous ; charge `core.js` uniquement en `scene`/`rotate` |
| Cœur WebGL2 | `web/static/js/bg/core.js` | `<= 10 KB` | Contexte WebGL2, suivi des ressources GPU, fondu des palettes de thème, `dispose()` sans fuite |
| Post-traitement et export | `web/static/js/bg/post.js` | Inclus dans `bg/` | Bloom FBO optionnel demi-résolution et export PNG `1080p`/`1440p`/`4K` |
| Entrées et maths | `web/static/js/bg/input.js`, `math.js` | Inclus dans `bg/` | Pointeur/tactile, vitesse de défilement, impulsions clavier, accéléromètre optionnel, PRNG |
| Panneau HUD | `web/static/js/bg/panel.js` | `<= 8 KB` | Popover `[BG]` chargé à la demande et copie de lien de partage |
| Manifeste et scènes | `web/static/js/bg/scenes.json`, `scenes/*.js` | `<= 6 KB` chacun | Registre des scènes et shaders WebGL2 + Canvas 2D |

Tous les scripts respectent strictement la CSP `script-src 'self'` sans `eval`, sans script inline et sans texte dessiné dans `<canvas>`.

## 2. Modes, replis et garde-fous de performance

Modes pris en charge selon les profils (`minimal` omet `background` ; `blog`/`community` utilisent `static` ; `full` utilise `scene`) :

- `scene` : affiche une scène mathématique procédurale choisie.
- `rotate` : alterne les scènes de `background_allowed_scenes` toutes les `background_rotate_interval_sec` secondes.
- `static` : affiche l'arrière-plan CSS léger sans téléchargement WebGL2.
- `off` : désactive totalement la couche d'arrière-plan.

Repli et protection automatique :

1. Passe automatiquement à `static` si `prefers-reduced-motion: reduce`, `navigator.connection.saveData === true` ou `navigator.hardwareConcurrency <= 2`.
2. Chaîne de repli `webgl2 -> canvas2d -> static -> off` avec gestion de `webglcontextlost`/`webglcontextrestored` sans fuite.
3. Plafond à 60 FPS sur bureau (`30 FPS` sur mobile), DPR borné (`<= 1.5`, ou `<= 1.0`), pause via `document.hidden`/`blur`/`IntersectionObserver`, et réduction de densité en cas de ralentissement.
4. Les écrans d'administration appliquent `.bg-quiet` pour préserver le contraste (`WCAG AA`).
5. **Recommandations de performance :** les scènes géométriques et attracteurs (`pcb-growth`, `rose-spirograph`, `lorenz`, `aizawa`, `clifford-attractor`, `de-jong`, `torus-knot`, `superformula`, `lissajous-ribbons`, `calabi-yau`, `flow-field`) consomment peu de remplissage GPU ; les shaders plein écran (`domain-coloring`, `mandelbrot-julia`, `wave-interference`) sollicitent davantage les pixels et réduisent automatiquement leur résolution si nécessaire.

## 3. Scènes mathématiques intégrées

Chaque scène réside dans `web/static/js/bg/scenes/` avec 3 presets dans `scenes.json` :

| ID de scène | Mathématiques | Presets (`scenes.json`) |
| :--- | :--- | :--- |
| `calabi-yau` | Projection de variété complexe $(z_1^n + z_2^n = 1)$ sur feuillets de Riemann | `quintic`, `cubic-wire`, `sextic-lattice` |
| `clifford-attractor` | Attracteur étrange trigonométrique 2D projeté en ruban 3D | `filament`, `nebula`, `crest` |
| `lorenz` | Intégration RK2 3D des équations de convection de Lorenz | `classical`, `tight-orbit`, `drift-points` |
| `flow-field` | Lignes de flux rotationnelles sur potentiels d'ondes multifréquences | `curl-stream`, `ion-mesh`, `micro-swarm` |
| `torus-knot` | Nœuds toriques 3D `(p, q)` tubulaires avec dégradé de longueur | `trefoil`, `cinquefoil`, `solenoid` |
| `superformula` | Superformule sphérique de Gielis à morphing continu entre formes | `star-shell`, `coral-torus`, `hyper-petal` |
| `lissajous-ribbons` | Rubans 3D de Lissajous avec dérive de phase fluide | `harmonic-3-2`, `braid-5-4`, `phase-weave` |
| `domain-coloring` | Coloration de fonction complexe par argument et lignes de module | `quintic-roots`, `mobius-poles`, `essential-wave` |
| `mandelbrot-julia` | Ensemble de Julia fluide dont `c` orbite et réagit au curseur | `dendrite-orbit`, `seahorse-julia`, `douady-rabbit` |
| `wave-interference` | Interférence d'ondes circulaires ; les clics créent de nouvelles sources | `ripple-tank`, `standing-lattice`, `sonar-pulse` |
| `rose-spirograph` | Hypotrochoïdes et rosaces à traînée lumineuse décroissante | `maurer-rose`, `epicycloid-bloom`, `lissajous-spiro` |
| `de-jong` | Attracteur chaotique de Peter de Jong teinté selon la vitesse | `silk-caustic`, `crystal-fold`, `aurora-web` |
| `aizawa` | Attracteur étrange 3D d'Aizawa intégré en RK2 en panache torique | `torus-plume`, `polar-vortex`, `halo-drift` |
| `pcb-growth` | Croissance procédurale de pistes PCB, pastilles et paquets lumineux | `bus-matrix`, `signal-pulse`, `trace-minimal` |

## 4. Contrôles HUD, entrées en direct et partage

- **Popover HUD (`#bg-toggle`) :** mode (`scene`, `rotate`, `static`, `off`), scène, preset, graine aléatoire, rendu (`surface+wireframe`, `surface`, `wireframe`, `points`), fusion (`normal`, `screen`, `add`, `overlay`, `difference`), bloom, accéléromètre et export PNG (`1080p`, `1440p`, `4K`).
- **Liens de partage :** ajoutez `#bg=<scene>:<seed>[:<preset>]` à l'URL :

```text
#bg=lorenz:node42:classical
```

- **Entrées interactives :** pointeur, défilement, ondes de clic et impulsions clavier hors champs `<input>`/`<textarea>`/`[contenteditable]`.
- **Effets liés aux événements (`effects.js` et `GET /api/sse/bg-events`) :** relaient de courts effets pour les modules actifs (`comments`, `reactions`, `notifications` ciblé par utilisateur, `moderation`, vibration légère des erreurs de formulaire). Atténués en administration, désactivés sous `prefers-reduced-motion: reduce` et réglables via HUD ou `background_event_effects`.
- **CLI et profil :** utilisez `bg status`, `bg scene <id>`, `bg mode <mode>`, `bg preset <id>` ou `bg seed <seed>`, et enregistrez via `POST /me/background` quand `accounts` est activé.

## 5. Ajouter une scène personnalisée

### 5.1 Implémenter le module de scène

Créez `web/static/js/bg/scenes/custom-harmonic.js` avec les méthodes (`init`, `resize`, `update`, `render`, `render2D`, `dispose`). Allouez les ressources via `ctx` et libérez-les dans `dispose()` pour éviter toute fuite :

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

### 5.2 Déclarer dans `scenes.json` et les locales

Ajoutez la scène dans `web/static/js/bg/scenes.json`, traduisez les clés `bg.scene.*` et `bg.preset.*` dans les 7 fichiers `web/locales/<lang>.json`, ajoutez son ID dans `background_allowed_scenes` et vérifiez avec `make ci` que le fichier reste `<= 6144` octets :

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
