[English](../en/BACKGROUNDS.md) | [Русский](../ru/BACKGROUNDS.md) | [Français](../fr/BACKGROUNDS.md) | [Español](../es/BACKGROUNDS.md) | [Deutsch](../de/BACKGROUNDS.md) | [Українська](../uk/BACKGROUNDS.md) | [日本語](../ja/BACKGROUNDS.md)

# Движок фона и математические сцены

Начиная с версии v2.0.0, SimpleCMS использует модульный математический WebGL2-движок фона на чистых ES-модулях без внешних зависимостей в `web/static/js/bg/`.

## 1. Архитектура и ленивая загрузка

HTML-шаблон подключает только лёгкий загрузчик `web/static/js/background.js` (`<= 4 KB`), когда модуль `background` включён. Если выбран режим `static` или `off`, ядро движка и сцены **вообще не скачиваются**.

| Компонент | Путь | Бюджет | Назначение |
| :--- | :--- | :--- | :--- |
| Загрузчик | `web/static/js/background.js` | `<= 4 KB` | Читает `localStorage`, хэш `#bg=`, настройки узла; грузит `core.js` только в `scene`/`rotate` |
| Ядро WebGL2 | `web/static/js/bg/core.js` | `<= 10 KB` | Контекст WebGL2, учёт ресурсов GPU, плавный переход палитр тем, восстановление контекста, `dispose()` |
| Постобработка и экспорт | `web/static/js/bg/post.js` | В составе `bg/` | FBO-bloom в половинном разрешении и экспорт PNG в `1080p`/`1440p`/`4K` |
| Ввод и математика | `web/static/js/bg/input.js`, `math.js` | В составе `bg/` | Указатель/тач, скорость скролла, импульсы ввода, опциональный акселерометр, ГПСЧ по seed |
| Панель HUD | `web/static/js/bg/panel.js` | `<= 8 KB` | Лениво загружаемый поповер `[BG]` и кнопка копирования ссылки |
| Манифест и сцены | `web/static/js/bg/scenes.json`, `scenes/*.js` | `<= 6 KB` каждая | Реестр сцен и процедурные шейдеры WebGL2 + Canvas 2D |

Все скрипты строго укладываются в CSP `script-src 'self'` без `eval`, inline-скриптов и рисования текста внутри `<canvas>`.

## 2. Режимы, фоллбэки и защита производительности

Поддерживаемые режимы фона в пресетах (`minimal` не содержит `background`; `blog`/`community` ставят `static`; `full` ставит `scene`):

- `scene`: фиксированная процедурная математическая сцена.
- `rotate`: цикличное переключение сцен из `background_allowed_scenes` каждые `background_rotate_interval_sec` секунд.
- `static`: лёгкий статичный CSS-фон (сетка/градиент) без загрузки WebGL2.
- `off`: полное отключение слоя фона.

Защита и деградация в рантайме:

1. При `prefers-reduced-motion: reduce`, `navigator.connection.saveData === true` или `navigator.hardwareConcurrency <= 2` автоматически включается `static`.
2. Цепочка рендера деградирует по цепочке `webgl2 -> canvas2d -> static -> off` с обработкой `webglcontextlost`/`webglcontextrestored` без утечек.
3. Частота кадров ограничена 60 FPS на десктопе (`30 FPS` на мобильных), DPR ограничен (`<= 1.5`, либо `<= 1.0` при слабом CPU), рендер ставится на паузу при `document.hidden`/`blur`/`IntersectionObserver`, а плотность геометрии снижается при просадках.
4. В админке класс `.bg-quiet` приглушает фон для сохранения контрасту (`WCAG AA`).
5. **Рекомендации по производительности:** геометрические и аттракторные сцены (`pcb-growth`, `rose-spirograph`, `lorenz`, `aizawa`, `clifford-attractor`, `de-jong`, `torus-knot`, `superformula`, `lissajous-ribbons`, `calabi-yau`, `flow-field`) дают минимальную нагрузку на пиксельный конвейер; полноэкранные фрагмент-шейдеры (`domain-coloring`, `mandelbrot-julia`, `wave-interference`) активнее нагружают GPU и автоматически ограничиваются адаптивным DPR/качеством.

## 3. Встроенные математические сцены

Каждая встроенная сцена лежит в `web/static/js/bg/scenes/` и имеет 3 пресета параметров в `scenes.json`:

| ID сцены | Математика | Пресеты (`scenes.json`) |
| :--- | :--- | :--- |
| `calabi-yau` | Проекция комплексного многообразия $(z_1^n + z_2^n = 1)$ по римановым листам | `quintic`, `cubic-wire`, `sextic-lattice` |
| `clifford-attractor` | Итеративный 2D тригонометрический странный аттрактор на ленточной поверхности | `filament`, `nebula`, `crest` |
| `lorenz` | 3D интегрирование системы конвекции Лоренца методом RK2 | `classical`, `tight-orbit`, `drift-points` |
| `flow-field` | Вихревые/градиентные линии тока по многочастотному волновому потенциалу | `curl-stream`, `ion-mesh`, `micro-swarm` |
| `torus-knot` | `(p, q)` трубчатый 3D торический узел с градиентом по длине кривой | `trefoil`, `cinquefoil`, `solenoid` |
| `superformula` | 3D суперформула Гилиса с плавным морфингом между радиальными формами | `star-shell`, `coral-torus`, `hyper-petal` |
| `lissajous-ribbons` | Гармонические 3D ленты Лиссажу с плавным фазовым дрейфом | `harmonic-3-2`, `braid-5-4`, `phase-weave` |
| `domain-coloring` | Раскраска комплексной функции по аргументу и изолиниям модуля | `quintic-roots`, `mobius-poles`, `essential-wave` |
| `mandelbrot-julia` | Множество Жюлиа с плавным дрейфом параметра `c` по орбите и от курсора | `dendrite-orbit`, `seahorse-julia`, `douady-rabbit` |
| `wave-interference` | Интерференция круговых волн; клики рождают новые источники | `ripple-tank`, `standing-lattice`, `sonar-pulse` |
| `rose-spirograph` | Гипотрохоиды и розы с затухающим светящимся следом по фазе | `maurer-rose`, `epicycloid-bloom`, `lissajous-spiro` |
| `de-jong` | Хаотический аттрактор Питера де Йонга с окраской по скорости точки | `silk-caustic`, `crystal-fold`, `aurora-web` |
| `aizawa` | 3D странный аттрактор Айзавы (интегрирование RK2 в тороидальный шлейф) | `torus-plume`, `polar-vortex`, `halo-drift` |
| `pcb-growth` | Прорастающие PCB-трассы под 0°/45°/90°, контактные площадки и пакеты данных | `bus-matrix`, `signal-pulse`, `trace-minimal` |

## 4. HUD-управление, живой ввод и публикация сцен

- **Поповер HUD (`#bg-toggle`):** выбор режима (`scene`, `rotate`, `static`, `off`), сцены, пресета, случайного seed, режима рендера (`surface+wireframe`, `surface`, `wireframe`, `points`), наложения (`normal`, `screen`, `add`, `overlay`, `difference`), bloom, акселерометра и экспорта PNG (`1080p`, `1440p`, `4K`).
- **Ссылки с параметрами:** добавьте хэш `#bg=<scene>:<seed>[:<preset>]`, чтобы поделиться конкретным состоянием:

```text
#bg=lorenz:node42:classical
```

- **Реакция на ввод:** реагирует на курсор, скролл, клик и нажатия клавиш вне полей `<input>`/`<textarea>`/`[contenteditable]`.
- **Эффекты на события приложения (`effects.js` и `GET /api/sse/bg-events`):** опционально реагируют на включённые модули (`comments` — мягкая вспышка у комментария, `reactions` — всплеск цвета, `notifications` — пульс в углу только для текущего получателя, `moderation` — отметка публикации, ошибки форм — лёгкое дрожание). В админке приглушены, при `prefers-reduced-motion: reduce` и отключении модулей не срабатывают, отключаются в HUD или через `background_event_effects`.
- **CLI и профиль:** команды `bg status`, `bg scene <id>`, `bg mode <mode>`, `bg preset <id>`, `bg seed <seed>` в терминале и сохранение на сервере через `POST /me/background` при активном `accounts`.

## 5. Как добавить свою сцену

### 5.1 Реализуйте модуль сцены

Создайте `web/static/js/bg/scenes/custom-harmonic.js` и экспортируйте объект с хуками жизненного цикла (`init`, `resize`, `update`, `render`, `render2D`, `dispose`). Регистрируйте GPU-ресурсы через хелперы `ctx` и освобождайте их в `dispose()`, чтобы при смене сцен не было утечек GL-объектов:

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

### 5.2 Зарегистрируйте в `scenes.json` и локалях

Добавьте описание в `web/static/js/bg/scenes.json`, переведите ключи `bg.scene.*` и `bg.preset.*` во всех 7 файлах `web/locales/<lang>.json`, добавьте ID в `background_allowed_scenes` и убедитесь через `make ci`, что файл укладывается в `<= 6144` байт:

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
