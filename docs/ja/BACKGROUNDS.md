[English](../en/BACKGROUNDS.md) | [Русский](../ru/BACKGROUNDS.md) | [Français](../fr/BACKGROUNDS.md) | [Español](../es/BACKGROUNDS.md) | [Deutsch](../de/BACKGROUNDS.md) | [Українська](../uk/BACKGROUNDS.md) | [日本語](../ja/BACKGROUNDS.md)

# バックグラウンドエンジンと数理シーン

SimpleCMS v2.0.0 は、`web/static/js/bg/` 配下の依存関係ゼロのバニラ ES モジュールによるモジュラー WebGL2 数理バックグラウンドエンジンを搭載しています。

## 1. アーキテクチャと遅延読み込み

`background` モジュールが有効な場合でも、HTML レイアウトが初期読み込みするのは `web/static/js/background.js`（`<= 4 KB`）のみです。`static` または `off` モードではエンジンコアとシーンファイルは**一切ダウンロードされません**。

| コンポーネント | パス | 容量上限 | 役割 |
| :--- | :--- | :--- | :--- |
| ローダー | `web/static/js/background.js` | `<= 4 KB` | `localStorage`・`#bg=` ハッシュ・設定・ガードを解決し、`scene`/`rotate` 時のみ `core.js` を読み込み |
| WebGL2 コア | `web/static/js/bg/core.js` | `<= 10 KB` | WebGL2 コンテキスト、GPU リソース追跡、テーマ配色のクロスフェード、リークなしの `dispose()` |
| ポスト処理・書き出し | `web/static/js/bg/post.js` | `bg/` 同梱 | 任意設定のハーフ解像度 FBO Bloom と `1080p`/`1440p`/`4K` PNG 書き出し |
| 入力・数学 | `web/static/js/bg/input.js`、`math.js` | `bg/` 同梱 | ポインター・スクロール速度・キー入力インパルス・オプトイン加速度センサー・決定論的 PRNG |
| HUD パネル | `web/static/js/bg/panel.js` | `<= 8 KB` | オンデマンド読み込みの `[BG]` ポップオーバーと共有リンクコピー |
| マニフェストとシーン | `web/static/js/bg/scenes.json`、`scenes/*.js` | 各 `<= 6 KB` | シーン一覧とプロシージャル WebGL2 + Canvas 2D シェーダー |

すべてのスクリプトは `eval` やインライン `<script>`、`<canvas>` 内テキスト描画を使わず、`script-src 'self'` CSP を厳密に満たします。

## 2. モード・フォールバック・性能保護

プリセットごとに利用可能なモード（`minimal` は `background` を含まず、`blog`/`community` は `static`、`full` は `scene` が既定）：

- `scene`: 指定したプロシージャル数理シーンを固定描画します。
- `rotate`: `background_allowed_scenes` を `background_rotate_interval_sec` 秒ごとに切り替えます。
- `static`: WebGL2 をダウンロードせずに軽量な CSS 背景を描画します。
- `off`: 背景レイヤーを完全に無効化します。

実行時フォールバックと自動負荷制御：

1. `prefers-reduced-motion: reduce`、`navigator.connection.saveData === true`、または `navigator.hardwareConcurrency <= 2` を検出すると自動的に `static` に切り替わります。
2. `webgl2 -> canvas2d -> static -> off` の順で自動フォールバックし、`webglcontextlost`/`webglcontextrestored` をリークなく処理します。
3. デスクトップは上限 60 FPS（モバイルは `30 FPS`）、DPR 上限（`<= 1.5` または低コア時は `<= 1.0`）、`document.hidden`/`blur`/`IntersectionObserver` による自動一時停止、負荷時のジオメトリ密度調整を行います。
4. 管理画面では `.bg-quiet` により背景コントラストを落とし、`WCAG AA` の可読性を維持します。
5. **パフォーマンス推奨事項:** 幾何・アトラクタ系シーン（`pcb-growth`、`rose-spirograph`、`lorenz`、`aizawa`、`clifford-attractor`、`de-jong`、`torus-knot`、`superformula`、`lissajous-ribbons`、`calabi-yau`、`flow-field`）は GPU 負荷が軽く、全画面フラグメントシェーダー（`domain-coloring`、`mandelbrot-julia`、`wave-interference`）は DPR と品質を自動スケーリングします。

## 3. 組み込み数理シーン

組み込みシーンは `web/static/js/bg/scenes/` に配置され、`scenes.json` で各 3 種類のプリセットを持ちます：

| シーン ID | 数学モデル | プリセット（`scenes.json`） |
| :--- | :--- | :--- |
| `calabi-yau` | リーマン面上の複素多様体 $(z_1^n + z_2^n = 1)$ 射影 | `quintic`, `cubic-wire`, `sextic-lattice` |
| `clifford-attractor` | リボン多様体へ写像した 2D 三角関数ストレンジアトラクタ | `filament`, `nebula`, `crest` |
| `lorenz` | ローレンツ対流方程式の 3D RK2 数値積分 | `classical`, `tight-orbit`, `drift-points` |
| `flow-field` | 多周波波動ポテンシャル上の回転・勾配流線アドベクション | `curl-stream`, `ion-mesh`, `micro-swarm` |
| `torus-knot` | 長さパラメータ勾配付き `(p, q)` トーラス結び目 3D チューブ | `trefoil`, `cinquefoil`, `solenoid` |
| `superformula` | 形状間を滑らかにモーフィングするギーリス 3D 超公式 | `star-shell`, `coral-torus`, `hyper-petal` |
| `lissajous-ribbons` | 位相ドリフトを伴う 3D リサジューリボン | `harmonic-3-2`, `braid-5-4`, `phase-weave` |
| `domain-coloring` | 偏角の配色と絶対値の等高線による複素関数可視化 | `quintic-roots`, `mobius-poles`, `essential-wave` |
| `mandelbrot-julia` | 軌道移動とカーソル追従を伴う滑らかなジュリア集合 | `dendrite-orbit`, `seahorse-julia`, `douady-rabbit` |
| `wave-interference` | クリックで波源が増える多点円形波の干渉パターン | `ripple-tank`, `standing-lattice`, `sonar-pulse` |
| `rose-spirograph` | 位相に沿って減衰発光する内トロコイド・バラ曲線トレイル | `maurer-rose`, `epicycloid-bloom`, `lissajous-spiro` |
| `de-jong` | 速度着色を施したピーター・デ・ヨングのカオス・アトラクタ | `silk-caustic`, `crystal-fold`, `aurora-web` |
| `aizawa` | RK2 積分で描く 3D 相澤ストレンジ・アトラクタのトーラス噴流 | `torus-plume`, `polar-vortex`, `halo-drift` |
| `pcb-growth` | 45°/90° 格子上に成長するプロシージャル PCB 配線と信号パケット | `bus-matrix`, `signal-pulse`, `trace-minimal` |

## 4. HUD 操作・ライブ入力・URL 共有

- **HUD ポップオーバー（`#bg-toggle`）:** モード（`scene`、`rotate`、`static`、`off`）、シーン、プリセット、シード再生成、描画スタイル（`surface+wireframe`、`surface`、`wireframe`、`points`）、ブレンドモード（`normal`、`screen`、`add`、`overlay`、`difference`）、Bloom、加速度センサー許可、PNG 書き出し（`1080p`、`1440p`、`4K`）を操作できます。
- **共有リンク:** URL ハッシュ `#bg=<scene>:<seed>[:<preset>]` で決定論的に同じシーンを共有できます：

```text
#bg=lorenz:node42:classical
```

- **ライブ入力ハブ:** ポインター座標、スクロール速度、クリック波紋、および `<input>`/`<textarea>`/`[contenteditable]` 外でのキー入力に反応します。
- **アプリイベント連動エフェクト（`effects.js` & `GET /api/sse/bg-events`）:** 有効化されたモジュール（`comments` フラッシュ、`reactions` 色彩バースト、認証済み受信者限定の `notifications` 隅パルス、`moderation` 公開演出、フォーム入力エラー時の微振動）を短時間表示します。管理画面では減衰され、`prefers-reduced-motion: reduce` では無効、HUD または `background_event_effects` で切り替え可能です。
- **CLI とプロフィール保存:** HUD ターミナルの `bg status`、`bg scene <id>`、`bg mode <mode>`、`bg preset <id>`、`bg seed <seed>` に加え、`accounts` 有効時は `POST /me/background` でサーバー保存できます。

## 5. カスタムシーンの追加方法

### 5.1 シーンモジュールの実装

`web/static/js/bg/scenes/custom-harmonic.js` を作成し、`init`、`resize`、`update`、`render`、`render2D`、`dispose` をエクスポートします。GPU オブジェクトは `ctx` 経由で生成し、シーン切り替え時のリークを防ぐため必ず `dispose()` で解放してください：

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

### 5.2 `scenes.json` とロケールへの登録

`web/static/js/bg/scenes.json` に定義を追加し、`bg.scene.*` と `bg.preset.*` を全 7 つの `web/locales/<lang>.json` に追加、`background_allowed_scenes` に ID を含めて `make ci` でファイルサイズが `<= 6144` バイト以内であることを確認します：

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
