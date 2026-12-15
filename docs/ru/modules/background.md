[English](../../en/modules/background.md) | [Русский](../../ru/modules/background.md) | [Français](../../fr/modules/background.md) | [Español](../../es/modules/background.md) | [Deutsch](../../de/modules/background.md) | [Українська](../../uk/modules/background.md) | [日本語](../../ja/modules/background.md)

# `background` — Математический WebGL2-движок фона

Отдаёт лениво загружаемый WebGL2-движок фона (`web/static/js/background.js` + `web/static/js/bg/core.js` + 14 сцен), фоллбэк на Canvas 2D, статичный CSS-фон, панель HUD, экспорт в PNG, эффекты на события (`effects.js`) и сохранение профиля `/me/background` (`v2.0.0`).

## 1. Назначение

- Отдаёт загрузчик `web/static/js/background.js` (`<= 4 KB`) и модули WebGL2 из `web/static/js/bg/` (`core.js <= 10 KB`, `scenes/*.js <= 6 KB`, `scenes.json`, `input.js`, `math.js`, `post.js`, `panel.js`) только в режимах `scene` и `rotate`.
- Отрисовывает 14 процедурных математических сцен (`calabi-yau`, `clifford-attractor`, `lorenz`, `flow-field`, `torus-knot`, `superformula`, `lissajous-ribbons`, `domain-coloring`, `mandelbrot-julia`, `wave-interference`, `rose-spirograph`, `de-jong`, `aizawa`, `pcb-growth`) в палитрах всех 5 тем с цепочкой фоллбэков `webgl2 -> canvas2d -> static -> off` и опциональными эффектами событий (`effects.js`).
- Предоставляет поповер `[BG]` в HUD (`panel.js`), обмен сценами через хэш `#bg=<scene>:<seed>[:<preset>]`, экспорт PNG `1080p`/`1440p`/`4K` и сохранение настроек в `POST /me/background` при активном модуле `accounts`.

## 2. Целевая аудитория

- Владельцы сайтов и пользователи, настраивающие фон в `[BG]` или `/_sysadmin/settings`, а также разработчики, добавляющие свои WebGL2/Canvas 2D-сцены.

## 3. Включение и отключение

- Управляется через `/setup`, `/_sysadmin/modules`, `SIMPLECMS_PRESET` или `SIMPLECMS_MODULES`. `minimal` не включает `background`; `blog` и `community` ставят `static`; `full` ставит `scene`.

```bash
curl -I http://127.0.0.1:8080/static/js/background.js
curl -s http://127.0.0.1:8080/static/js/bg/scenes.json
```

## 4. Настройки

| Ключ | Допустимые значения | По умолчанию | Описание |
| :--- | :--- | :--- | :--- |
| `default_background` | `scene`, `rotate`, `static`, `off` | `static` (`scene` в `full`) | Режим движка фона |
| `background_default_scene` | `calabi-yau`, `clifford-attractor`, `lorenz`, `flow-field` | `calabi-yau` | Стартовая математическая сцена |
| `background_allowed_scenes` | список ID через запятую или `*` | `calabi-yau,clifford-attractor,lorenz,flow-field` | Сцены, разрешённые в HUD и ротации |
| `background_rotate_interval_sec` | `10`–`3600` | `120` | Интервал смены сцен в секундах (`rotate`) |
| `background_event_effects` | `on`, `off` | `on` | Эффекты на события EventBus и ошибки форм |

## 5. Переменные окружения

| Переменная | По умолчанию | Обязательна | Описание |
| :--- | :--- | :--- | :--- |
| — | — | — | Управляется через настройки БД, CLI `bg`, HUD и `/me/background` |

## 6. Права доступа

| Право | Роли | Область |
| :--- | :--- | :--- |
| `background.manage` | Admin | Настройка режима фона, сцены по умолчанию, списка сцен и интервала ротации |

## 7. Маршруты

| Метод | Путь | Доступ / Право | Поведение при отключении |
| :--- | :--- | :--- | :--- |
| `GET` | `/static/js/background.js` | Публичный статический файл | Обычный `404 Not Found` |
| `GET` | `/static/js/bg/*` | Публичные модули (ленивая загрузка в `scene`/`rotate`) | Обычный `404 Not Found` |
| `GET` | `/api/sse/bg-events` | Публичный / профиль (`notifications` только владельцу) | Обычный `404 Not Found` |
| `POST` | `/me/background` | Авторизованный пользователь (`accounts`) + CSRF | Обычный `404 Not Found` |

## 8. Приватность и IP

- Никаких трекинг-cookie для публичного трафика; настройки гостя хранятся в `localStorage`, а у авторизованных — также в `/me/background`.
- Никаких внешних CDN, удалённых шейдеров и исходящих запросов; `background` соблюдает строгую CSP `script-src 'self'` без `eval` и inline-скриптов.
- Акселерометр на мобильных выключен по умолчанию и включается только по явному действию пользователя в HUD.

## 9. Типичные сценарии

1. Проверьте во вкладке `Network` в режиме `blog` (`static`), что `bg/core.js` не загружается, пока не выбран режим `scene`.
2. Меняйте сцену, пресет, seed, bloom и режим наложения в HUD (`#bg-toggle`) или делитесь ссылкой `#bg=lorenz:node42:classical`.

## 10. Диагностика

- **`/static/js/background.js` или `/static/js/bg/*` отдаёт `404 Not Found`:** включите `background` в `/_sysadmin/modules` или `SIMPLECMS_MODULES`.
- **Фон сам переключился на `static`:** сработала защита (`prefers-reduced-motion: reduce`, `saveData`, `hardwareConcurrency <= 2` или отсутствие WebGL2/Canvas 2D).

## 11. Жизненный цикл данных при отключении

При отключении модуля маршруты `/static/js/background.js`, `/static/js/bg/*` и `/me/background` возвращают `404 Not Found`, но таблица `user_bg_prefs` и записи в `settings` сохраняются.

## 12. Связанные модули

Подробное руководство по движку и созданию своих сцен — в [`BACKGROUNDS.md`](../BACKGROUNDS.md):

- [`core`](core.md)
- [`accounts`](accounts.md)
- [`i18n`](i18n.md)
- [BACKGROUNDS.md](../BACKGROUNDS.md) | [MODULES.md](../MODULES.md) | [CONFIGURATION.md](../CONFIGURATION.md)
