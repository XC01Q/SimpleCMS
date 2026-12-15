[English](../en/BACKGROUNDS.md) | [Русский](../ru/BACKGROUNDS.md) | [Français](../fr/BACKGROUNDS.md) | [Español](../es/BACKGROUNDS.md) | [Deutsch](../de/BACKGROUNDS.md) | [Українська](../uk/BACKGROUNDS.md) | [日本語](../ja/BACKGROUNDS.md)

# Рушій фону та математичні сцени

Починаючи з v2.0.0, SimpleCMS використовує модульний математичний WebGL2-рушій фону на чистих ES-модулях без зовнішніх залежностей у `web/static/js/bg/`.

## 1. Архітектура та ліниве завантаження

HTML-шаблон підключає лише легкий завантажувач `web/static/js/background.js` (`<= 4 KB`), коли модуль `background` увімкнений. У режимах `static` або `off` ядро рушія та сцени **взагалі не завантажуються**.

| Компонент | Шлях | Бюджет | Призначення |
| :--- | :--- | :--- | :--- |
| Завантажувач | `web/static/js/background.js` | `<= 4 KB` | Читає `localStorage`, хеш `#bg=`, налаштування вузла; вантажить `core.js` лише в `scene`/`rotate` |
| Ядро WebGL2 | `web/static/js/bg/core.js` | `<= 10 KB` | Контекст WebGL2, облік ресурсів GPU, плавний перехід палітр тем, відновлення контексту, `dispose()` |
| Постобробка й експорт | `web/static/js/bg/post.js` | У складі `bg/` | FBO-bloom у половинній роздільності та експорт PNG `1080p`/`1440p`/`4K` |
| Введення та математика | `web/static/js/bg/input.js`, `math.js` | У складі `bg/` | Курсор/тач, швидкість прокрутки, імпульси введення, опційний акселерометр, ГПВЧ за seed |
| Панель HUD | `web/static/js/bg/panel.js` | `<= 8 KB` | Ліниво завантажуваний поповер `[BG]` та копіювання посилання |
| Маніфест і сцени | `web/static/js/bg/scenes.json`, `scenes/*.js` | `<= 6 KB` кожна | Реєстр сцен і процедурні шейдери WebGL2 + Canvas 2D |

Усі скрипти суворо дотримуються CSP `script-src 'self'` без `eval`, inline-скриптів і малювання тексту всередині `<canvas>`.

## 2. Режими, фолбеки та захист продуктивності

Підтримувані режими фону в пресетах (`minimal` не включає `background`; `blog`/`community` ставлять `static`; `full` ставить `scene`):

- `scene`: фіксована процедурна математична сцена.
- `rotate`: циклічне перемикання сцен із `background_allowed_scenes` кожні `background_rotate_interval_sec` секунд.
- `static`: легкий статичний CSS-фон без завантаження WebGL2.
- `off`: повне вимкнення шару фону.

Захист і деградація в рантаймі:

1. За `prefers-reduced-motion: reduce`, `navigator.connection.saveData === true` або `navigator.hardwareConcurrency <= 2` автоматично вмикається `static`.
2. Ланцюжок рендеру деградує як `webgl2 -> canvas2d -> static -> off` із коректною обробкою `webglcontextlost`/`webglcontextrestored` без витоків.
3. Частота кадрів обмежена 60 FPS на десктопі (`30 FPS` на мобільних), DPR обмежено (`<= 1.5` або `<= 1.0`), пауза при `document.hidden`/`blur`/`IntersectionObserver`, адаптивне зменшення щільності.
4. В адмінці клас `.bg-quiet` приглушує фон для збереження контрасту (`WCAG AA`).
5. **Рекомендації щодо продуктивності:** геометричні й атракторні сцени (`pcb-growth`, `rose-spirograph`, `lorenz`, `aizawa`, `clifford-attractor`, `de-jong`, `torus-knot`, `superformula`, `lissajous-ribbons`, `calabi-yau`, `flow-field`) дають мінімальне навантаження на піксельний конвеєр; повноекранні фрагментні шейдери (`domain-coloring`, `mandelbrot-julia`, `wave-interference`) масштабують DPR та якість автоматично.

## 3. Вбудовані математичні сцени

Кожна вбудована сцена лежить у `web/static/js/bg/scenes/` та має 3 пресети в `scenes.json`:

| ID сцени | Математика | Пресети (`scenes.json`) |
| :--- | :--- | :--- |
| `calabi-yau` | Проєкція комплексного многовиду $(z_1^n + z_2^n = 1)$ по ріманових аркушах | `quintic`, `cubic-wire`, `sextic-lattice` |
| `clifford-attractor` | Ітеративний 2D тригонометричний дивний атрактор на стрічковій поверхні | `filament`, `nebula`, `crest` |
| `lorenz` | 3D інтегрування системи конвекції Лоренца методом RK2 | `classical`, `tight-orbit`, `drift-points` |
| `flow-field` | Вихрові та градієнтні лінії течії по багаточастотному хвильовому потенціалу | `curl-stream`, `ion-mesh`, `micro-swarm` |
| `torus-knot` | `(p, q)` трубчастий 3D торичний вузол із градієнтом уздовж кривої | `trefoil`, `cinquefoil`, `solenoid` |
| `superformula` | 3D суперформула Гіліса з плавним морфінгом між формами | `star-shell`, `coral-torus`, `hyper-petal` |
| `lissajous-ribbons` | Гармонійні 3D стрічки Ліссажу з плавним фазовим дрейфом | `harmonic-3-2`, `braid-5-4`, `phase-weave` |
| `domain-coloring` | Забарвлення комплексної функції за аргументом та ізолініями модуля | `quintic-roots`, `mobius-poles`, `essential-wave` |
| `mandelbrot-julia` | Множина Жюліа з дрейфом параметра `c` по кривій та реакцією на курсор | `dendrite-orbit`, `seahorse-julia`, `douady-rabbit` |
| `wave-interference` | Інтерференція кругових хвиль; кліки народжують нові джерела | `ripple-tank`, `standing-lattice`, `sonar-pulse` |
| `rose-spirograph` | Гіпотрохоїди й троянди зі згасним світним слідом уздовж фази | `maurer-rose`, `epicycloid-bloom`, `lissajous-spiro` |
| `de-jong` | Хаотичний атрактор Пітера де Йонга із забарвленням за швидкістю | `silk-caustic`, `crystal-fold`, `aurora-web` |
| `aizawa` | 3D дивний атрактор Айзави (інтегрування RK2 у тороїдальний шлейф) | `torus-plume`, `polar-vortex`, `halo-drift` |
| `pcb-growth` | Проростаючі PCB-траси під 0°/45°/90°, контактні майданчики й пакети | `bus-matrix`, `signal-pulse`, `trace-minimal` |

## 4. Керування HUD, живе введення та поширення

- **Поповер HUD (`#bg-toggle`):** вибір режиму (`scene`, `rotate`, `static`, `off`), сцени, пресету, випадкового seed, стилю (`surface+wireframe`, `surface`, `wireframe`, `points`), накладання (`normal`, `screen`, `add`, `overlay`, `difference`), bloom, акселерометра та експорту PNG (`1080p`, `1440p`, `4K`).
- **Посилання з параметрами:** додайте хеш `#bg=<scene>:<seed>[:<preset>]`, щоб поділитися станом:

```text
#bg=lorenz:node42:classical
```

- **Реакція на введення:** реагує на курсор, прокрутку, клік і натискання клавіш поза `<input>`/`<textarea>`/`[contenteditable]`.
- **Ефекти подій застосунку (`effects.js` і `GET /api/sse/bg-events`):** опційно реагують на ввімкнені модулі (`comments` — м'який спалах, `reactions` — сплеск кольору, `notifications` — пульс у куті лише для поточного отримувача, `moderation` — відмітка публікації, помилки форм — легке тремтіння). Приглушені в адмінці, вимикаються при `prefers-reduced-motion: reduce`, у HUD або через `background_event_effects`.
- **CLI та профіль:** команди `bg status`, `bg scene <id>`, `bg mode <mode>`, `bg preset <id>`, `bg seed <seed>` та збереження через `POST /me/background` при активному `accounts`.

## 5. Як додати власну сцену

### 5.1 Реалізуйте модуль сцени

Створіть `web/static/js/bg/scenes/custom-harmonic.js` з хуками життєвого циклу (`init`, `resize`, `update`, `render`, `render2D`, `dispose`). Реєструйте GPU-ресурси через хелпери `ctx` і звільняйте їх у `dispose()`, щоб уникнути витоків GL-об'єктів:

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

### 5.2 Зареєструйте в `scenes.json` та локалях

Додайте запис у `web/static/js/bg/scenes.json`, перекладіть ключі `bg.scene.*` і `bg.preset.*` у всіх 7 файлах `web/locales/<lang>.json`, додайте ID до `background_allowed_scenes` і перевірте через `make ci`, що розмір файлу `<= 6144` байт:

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
