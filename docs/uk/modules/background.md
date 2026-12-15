[English](../../en/modules/background.md) | [Русский](../../ru/modules/background.md) | [Français](../../fr/modules/background.md) | [Español](../../es/modules/background.md) | [Deutsch](../../de/modules/background.md) | [Українська](../../uk/modules/background.md) | [日本語](../../ja/modules/background.md)

# `background` — Математичний WebGL2-рушій фону

Віддає ліниво завантажуваний WebGL2-рушій фону (`web/static/js/background.js` + `web/static/js/bg/core.js` + 14 сцен), фолбек на Canvas 2D, статичний CSS-фон, панель HUD, експорт PNG, ефекти на події (`effects.js`) та збереження профілю `/me/background` (`v2.0.0`).

## 1. Що робить

- Віддає завантажувач `web/static/js/background.js` (`<= 4 KB`) та модулі WebGL2 з `web/static/js/bg/` (`core.js <= 10 KB`, `scenes/*.js <= 6 KB`, `scenes.json`, `input.js`, `math.js`, `post.js`, `panel.js`) лише у режимах `scene` або `rotate`.
- Малює 14 процедурних математичних сцен (`calabi-yau`, `clifford-attractor`, `lorenz`, `flow-field`, `torus-knot`, `superformula`, `lissajous-ribbons`, `domain-coloring`, `mandelbrot-julia`, `wave-interference`, `rose-spirograph`, `de-jong`, `aizawa`, `pcb-growth`) у палітрах усіх 5 тем із ланцюжком фолбеків `webgl2 -> canvas2d -> static -> off` та опційними ефектами подій (`effects.js`).
- Надає поповер `[BG]` у HUD (`panel.js`), обмін сценами через хеш `#bg=<scene>:<seed>[:<preset>]`, експорт PNG `1080p`/`1440p`/`4K` та збереження налаштувань у `POST /me/background` за активного модуля `accounts`.

## 2. Для кого призначений

- Власників сайтів і відвідувачів, які налаштовують фон у `[BG]` або `/_sysadmin/settings`, а також розробників власних WebGL2/Canvas 2D-сцен.

## 3. Увімкнення та вимкнення

- Керується через `/setup`, `/_sysadmin/modules`, `SIMPLECMS_PRESET` або `SIMPLECMS_MODULES`. `minimal` не включає `background`; `blog` і `community` ставлять `static`; `full` ставить `scene`.

```bash
curl -I http://127.0.0.1:8080/static/js/background.js
curl -s http://127.0.0.1:8080/static/js/bg/scenes.json
```

## 4. Налаштування

| Ключ | Дозволені значення | Типово | Опис |
| :--- | :--- | :--- | :--- |
| `default_background` | `scene`, `rotate`, `static`, `off` | `static` (`scene` у `full`) | Режим рушія фону |
| `background_default_scene` | `calabi-yau`, `clifford-attractor`, `lorenz`, `flow-field` | `calabi-yau` | Початкова математична сцена |
| `background_allowed_scenes` | ID сцен через кому або `*` | `calabi-yau,clifford-attractor,lorenz,flow-field` | Сцени, дозволені в HUD та ротації |
| `background_rotate_interval_sec` | `10`–`3600` | `120` | Інтервал зміни сцен у секундах (`rotate`) |
| `background_event_effects` | `on`, `off` | `on` | Ефекти на події EventBus та помилки форм |

## 5. Змінні середовища

| Змінна | Типово | Обов'язкова | Опис |
| :--- | :--- | :--- | :--- |
| — | — | — | Керується через налаштування БД, CLI `bg`, HUD і `/me/background` |

## 6. Дозволи

| Дозвіл | Ролі | Область |
| :--- | :--- | :--- |
| `background.manage` | Admin | Налаштування режиму фону, типової сцени, списку дозволених сцен та ротації |

## 7. Маршрути

| Метод | Шлях | Доступ / Дозвіл | Поведінка при вимкненні |
| :--- | :--- | :--- | :--- |
| `GET` | `/static/js/background.js` | Публічний статичний файл | Однорідний `404 Not Found` |
| `GET` | `/static/js/bg/*` | Статичні модулі (ліниве завантаження в `scene`/`rotate`) | Однорідний `404 Not Found` |
| `GET` | `/api/sse/bg-events` | Публічний / профіль (`notifications` лише власнику) | Однорідний `404 Not Found` |
| `POST` | `/me/background` | Автентифікований користувач (`accounts`) + CSRF | Однорідний `404 Not Found` |

## 8. Приватність та IP

- Жодних трекінг-cookie для публічного трафіку; вподобання гостя зберігаються в `localStorage`, а авторизованих користувачів — також у `/me/background`.
- Жодних зовнішніх CDN, віддалених шейдерів чи вихідних запитів; сувора відповідність CSP `script-src 'self'` без `eval` та inline-скриптів.
- Мобільний акселерометр вимкнений типово й вмикається лише явною дією користувача в HUD.

## 9. Типові сценарії

1. Перевірте у вкладці `Network` за пресета `blog` (`static`), що `bg/core.js` не завантажується до переходу в режим `scene`.
2. Перемикайте сцену, пресет, seed, bloom або режим змішування у HUD (`#bg-toggle`) або діліться посиланням `#bg=lorenz:node42:classical`.

## 10. Усунення несправностей

- **`/static/js/background.js` або `/static/js/bg/*` повертає `404 Not Found`:** увімкніть `background` у `/_sysadmin/modules` або `SIMPLECMS_MODULES`.
- **Рушій сам перемикається на `static`:** спрацював захист (`prefers-reduced-motion: reduce`, `saveData`, `hardwareConcurrency <= 2` або відсутній WebGL2/Canvas 2D).

## 11. Життєвий цикл даних при вимкненні

У разі вимкнення `background` маршрути `/static/js/background.js`, `/static/js/bg/*` і `/me/background` повертають `404 Not Found`, але таблиця `user_bg_prefs` і записи в `settings` зберігаються.

## 12. Пов'язані модулі

Повний посібник із рушія та створення власних сцен — у [`BACKGROUNDS.md`](../BACKGROUNDS.md):

- [`core`](core.md)
- [`accounts`](accounts.md)
- [`i18n`](i18n.md)
- [BACKGROUNDS.md](../BACKGROUNDS.md) | [MODULES.md](../MODULES.md) | [CONFIGURATION.md](../CONFIGURATION.md)
