[English](../../en/modules/background.md) | [Русский](../../ru/modules/background.md) | [Français](../../fr/modules/background.md) | [Español](../../es/modules/background.md) | [Deutsch](../../de/modules/background.md) | [Українська](../../uk/modules/background.md) | [日本語](../../ja/modules/background.md)

# `background` — Moteur d'arrière-plan mathématique WebGL2

Sert le moteur WebGL2 à chargement paresseux (`web/static/js/background.js` + `web/static/js/bg/core.js` + 14 scènes), le repli Canvas 2D, l'arrière-plan statique CSS, le panneau HUD, l'export PNG, les effets d'événements (`effects.js`) et les préférences `/me/background` (`v2.0.0`).

## 1. Fonctionnement

- Sert `web/static/js/background.js` (`<= 4 KB`) et les modules `web/static/js/bg/` (`core.js <= 10 KB`, `scenes/*.js <= 6 KB`, `scenes.json`, `input.js`, `math.js`, `post.js`, `panel.js`) uniquement lorsque le mode `scene` ou `rotate` est actif.
- Affiche 14 scènes procédurales (`calabi-yau`, `clifford-attractor`, `lorenz`, `flow-field`, `torus-knot`, `superformula`, `lissajous-ribbons`, `domain-coloring`, `mandelbrot-julia`, `wave-interference`, `rose-spirograph`, `de-jong`, `aizawa`, `pcb-growth`) synchronisées aux 5 thèmes avec la chaîne de repli `webgl2 -> canvas2d -> static -> off` et effets d'événements (`effects.js`).
- Fournit le panneau HUD `[BG]` (`panel.js`), le partage par hash `#bg=<scene>:<seed>[:<preset>]`, l'export PNG `1080p`/`1440p`/`4K` et `POST /me/background` lorsque `accounts` est activé.

## 2. Public concerné

- Administrateurs et visiteurs configurant l'arrière-plan dans `[BG]` ou `/_sysadmin/settings`, ainsi que les développeurs créant de nouvelles scènes WebGL2/Canvas 2D.

## 3. Activation et désactivation

- Configurable dans `/setup`, `/_sysadmin/modules`, `SIMPLECMS_PRESET` ou `SIMPLECMS_MODULES`. `minimal` omet `background` ; `blog` et `community` utilisent `static` ; `full` utilise `scene`.

```bash
curl -I http://127.0.0.1:8080/static/js/background.js
curl -s http://127.0.0.1:8080/static/js/bg/scenes.json
```

## 4. Paramètres

| Clé | Valeurs autorisées | Défaut | Description |
| :--- | :--- | :--- | :--- |
| `default_background` | `scene`, `rotate`, `static`, `off` | `static` (`scene` dans `full`) | Mode du moteur d'arrière-plan |
| `background_default_scene` | `calabi-yau`, `clifford-attractor`, `lorenz`, `flow-field` | `calabi-yau` | Scène mathématique initiale |
| `background_allowed_scenes` | IDs séparés par des virgules ou `*` | `calabi-yau,clifford-attractor,lorenz,flow-field` | Scènes autorisées dans le HUD et la rotation |
| `background_rotate_interval_sec` | `10`–`3600` | `120` | Intervalle de rotation en secondes (`rotate`) |
| `background_event_effects` | `on`, `off` | `on` | Signaux visuels sur événements et formulaires |

## 5. Variables d'environnement

| Variable | Défaut | Requis | Description |
| :--- | :--- | :--- | :--- |
| — | — | — | Piloté via les réglages SQLite, CLI `bg`, HUD et `/me/background` |

## 6. Permissions

| Permission | Rôles | Portée |
| :--- | :--- | :--- |
| `background.manage` | Admin | Configurer le mode par défaut, la scène initiale, la liste autorisée et la rotation |

## 7. Routes

| Méthode | Chemin | Auth / Permission | Comportement si désactivé |
| :--- | :--- | :--- | :--- |
| `GET` | `/static/js/background.js` | Ressource statique publique | `404 Not Found` uniforme |
| `GET` | `/static/js/bg/*` | Modules statiques (chargement paresseux en `scene`/`rotate`) | `404 Not Found` uniforme |
| `GET` | `/api/sse/bg-events` | Public / connecté (`notifications` ciblées) | `404 Not Found` uniforme |
| `POST` | `/me/background` | Utilisateur authentifié (`accounts`) + CSRF | `404 Not Found` uniforme |

## 8. Confidentialité et IP

- Aucun cookie de suivi sur le trafic public ; les préférences restent dans `localStorage` ou dans `/me/background` pour les utilisateurs connectés.
- Aucun CDN externe, shader distant ni requête sortante ; respect strict de la CSP `script-src 'self'` sans `eval` ni script inline.
- L'accéléromètre mobile est désactivé par défaut et requiert une action explicite dans le HUD.

## 9. Scénarios courants

1. Vérifier dans l'onglet `Network` en mode `blog` (`static`) que `bg/core.js` n'est pas téléchargé avant de basculer en mode `scene`.
2. Changer de scène, preset, seed, bloom ou mode de fusion dans `[BG]` (`#bg-toggle`) ou partager une URL `#bg=lorenz:node42:classical`.

## 10. Dépannage

- **`/static/js/background.js` ou `/static/js/bg/*` renvoie `404 Not Found` :** activez `background` dans `/_sysadmin/modules` ou `SIMPLECMS_MODULES`.
- **Le moteur repasse automatiquement sur `static` :** `prefers-reduced-motion: reduce`, `saveData`, `hardwareConcurrency <= 2` ou l'absence de WebGL2/Canvas 2D a déclenché le garde-fou.

## 11. Cycle de vie des données lors de la désactivation

Désactiver `background` renvoie `404 Not Found` sur `/static/js/background.js`, `/static/js/bg/*` et `/me/background` tout en conservant les lignes `user_bg_prefs` et `settings`.

## 12. Modules associés

Consultez le guide complet et le tutoriel d'ajout de scène dans [`BACKGROUNDS.md`](../BACKGROUNDS.md) :

- [`core`](core.md)
- [`accounts`](accounts.md)
- [`i18n`](i18n.md)
- [BACKGROUNDS.md](../BACKGROUNDS.md) | [MODULES.md](../MODULES.md) | [CONFIGURATION.md](../CONFIGURATION.md)
