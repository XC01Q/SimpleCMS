[English](../../en/modules/background.md) | [Русский](../../ru/modules/background.md) | [Français](../../fr/modules/background.md) | [Español](../../es/modules/background.md) | [Deutsch](../../de/modules/background.md) | [Українська](../../uk/modules/background.md) | [日本語](../../ja/modules/background.md)

# `background` — Генеративный фон

Управляет процедурным фоном Canvas 2D (`web/static/js/background.js`) с адаптивным FPS, поддержкой `prefers-reduced-motion` и статичным SVG-фоллбэком.

## 1. Что делает модуль

- Управляет процедурным фоном Canvas 2D (`web/static/js/background.js`) с адаптивным FPS, поддержкой `prefers-reduced-motion` и статичным SVG-фоллбэком.
- Реализует контракт `module.Module` в `internal/modules/background` без прямых импортов соседних модулей.

## 2. Для кого предназначен

- Администраторы и владельцы сайтов, настраивающие состав CMS через пресеты или `/_sysadmin/modules`.

## 3. Включение и отключение

- Включается и отключается через `/setup`, `/_sysadmin/modules`, `SIMPLECMS_PRESET` или `SIMPLECMS_MODULES`. Модуль `core` всегда активен.

```bash
curl -I http://127.0.0.1:8080/static/js/background.js
```

## 4. Настройки

| Ключ | Значения | По умолчанию | Описание |
| :--- | :--- | :--- | :--- |
| `default_background` | `generative`, `static`, `off` | `static` (`generative` in `full`) | Background rendering mode |

## 5. Переменные окружения

| Переменная | По умолчанию | Обязательна | Описание |
| :--- | :--- | :--- | :--- |
| — | — | — | None |

## 6. Права доступа

| Право | Роли | Область |
| :--- | :--- | :--- |
| `background.manage` | Admin | Configure default background rendering mode |

## 7. Маршруты

| Метод | Путь | Доступ | Поведение при отключении |
| :--- | :--- | :--- | :--- |
| `GET` | `/static/js/background.js` | Public static asset | Plain `404 Not Found` |

## 8. Приватность и IP

- Без cookie для обычных посетителей.
- Сырые IP-адреса не сохраняются в БД.
- Исходящие запросы используют таймауты, запрет редиректов и нейтральный `User-Agent`.

## 9. Типовые сценарии

1. Примените нужный пресет (`minimal`, `blog`, `community` или `full`) в `/_sysadmin/modules`.
2. Убедитесь, что при отключении маршруты отдают ровный `404 Not Found`.

## 10. Диагностика и устранение неполадок

- **Маршрут возвращает `404 Not Found`:** проверьте, включён ли `background` в `/_sysadmin/modules` или `SIMPLECMS_MODULES`.

## 11. Жизненный цикл данных при отключении или удалении

При выключении `background` скрываются пункты меню, останавливаются фоновые задачи, но таблицы SQLite и настройки полностью сохраняются.

## 12. Связанные модули

Связанные модули и руководства:

- [`core`](core.md)
- [`datalogs`](datalogs.md)
- [`constructs`](constructs.md)
- [MODULES.md](../MODULES.md) | [CONFIGURATION.md](../CONFIGURATION.md)
