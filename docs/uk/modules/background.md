[English](../../en/modules/background.md) | [Русский](../../ru/modules/background.md) | [Français](../../fr/modules/background.md) | [Español](../../es/modules/background.md) | [Deutsch](../../de/modules/background.md) | [Українська](../../uk/modules/background.md) | [日本語](../../ja/modules/background.md)

# `background` — Генеративний фон

Керує процедурним фоном Canvas 2D (`web/static/js/background.js`) з адаптивним обмеженням FPS, підтримкою `prefers-reduced-motion` і статичним SVG-фолбеком.

## 1. Що робить модуль

- Керує процедурним фоном Canvas 2D (`web/static/js/background.js`) з адаптивним обмеженням FPS, підтримкою `prefers-reduced-motion` і статичним SVG-фолбеком.
- Реалізує контракт `module.Module` у `internal/modules/background` без прямих імпортів інших модулів.

## 2. Для кого призначений

- Адміністратори та власники сайтів, які керують складом CMS через пресети або `/_sysadmin/modules`.

## 3. Увімкнення та вимкнення

- Керується через `/setup`, `/_sysadmin/modules`, `SIMPLECMS_PRESET` або `SIMPLECMS_MODULES` (`core` завжди увімкнений).

```bash
curl -I http://127.0.0.1:8080/static/js/background.js
```

## 4. Налаштування

| Ключ | Значення | Типово | Опис |
| :--- | :--- | :--- | :--- |
| `default_background` | `generative`, `static`, `off` | `static` (`generative` in `full`) | Background rendering mode |

## 5. Змінні середовища

| Змінна | Типово | Обов'язкова | Опис |
| :--- | :--- | :--- | :--- |
| — | — | — | None |

## 6. Права доступу

| Право | Ролі | Область |
| :--- | :--- | :--- |
| `background.manage` | Admin | Configure default background rendering mode |

## 7. Маршрути

| Метод | Шлях | Доступ | Поведінка коли вимкнено |
| :--- | :--- | :--- | :--- |
| `GET` | `/static/js/background.js` | Public static asset | Plain `404 Not Found` |

## 8. Приватність і IP

- Жодних cookie для публічних відвідувачів.
- Сирі IP-адреси не зберігаються.
- Вихідні запити використовують таймаути, заборону редиректів і нейтральний `User-Agent`.

## 9. Типові сценарії

1. Оберіть пресет (`minimal`, `blog`, `community`, `full`) у `/_sysadmin/modules`.
2. Переконайтеся, що вимкнені маршрути повертають однаковий `404 Not Found`.

## 10. Діагностика та вирішення проблем

- **Маршрут повертає `404 Not Found`:** перевірте статус `background` у `/_sysadmin/modules` або `SIMPLECMS_MODULES`.

## 11. Життєвий цикл даних після вимкнення або видалення

Вимкнення `background` зупиняє маршрути та фонові завдання, повністю зберігаючи дані у SQLite.

## 12. Пов'язані модулі

Пов'язані модулі та документи:

- [`core`](core.md)
- [`datalogs`](datalogs.md)
- [`constructs`](constructs.md)
- [MODULES.md](../MODULES.md) | [CONFIGURATION.md](../CONFIGURATION.md)
