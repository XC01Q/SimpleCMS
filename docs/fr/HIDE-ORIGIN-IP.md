[English](../en/HIDE-ORIGIN-IP.md) | [Русский](../ru/HIDE-ORIGIN-IP.md) | [Français](../fr/HIDE-ORIGIN-IP.md) | [Español](../es/HIDE-ORIGIN-IP.md) | [Deutsch](../de/HIDE-ORIGIN-IP.md) | [Українська](../uk/HIDE-ORIGIN-IP.md) | [日本語](../ja/HIDE-ORIGIN-IP.md)

# Masquer l'IP d'origine et guide OPSEC

Guide pratique pour dissimuler l'IP réelle du serveur d'origine derrière Cloudflare et réduire les empreintes HTTP, DNS, TLS et Git.

## 1. Modèle de menaces et fuites d'IP d'origine

Même derrière Cloudflare, des scanners automatisés retrouvent l'IP d'un VPS par six vecteurs courants :

1. **Scan IPv4 mondial (Shodan, Censys, ZMap) :** des bots interrogent `:80`, `:443` et `:8080` pour recouper titre du site, favicon, certificat TLS ou `/api/health`.
2. **Journaux Certificate Transparency (crt.sh) :** émettre ne serait-ce qu'un certificat public Let's Encrypt directement depuis le VPS relie votre domaine et votre IP pour toujours.
3. **Historique DNS (SecurityTrails, ViewDNS) :** un seul enregistrement `A`/`AAAA` non proxifié avant Cloudflare reste archivé publiquement à vie.
4. **Messagerie et sous-domaines :** `MX`, `SPF` (`ip4:...`) ou sous-domaines en nuage gris (`mail.`, `direct.`, `dev.`) exposent directement l'hôte.
5. **Empreintes HTTP :** en-têtes `Server`, `X-Powered-By`, `<meta name="generator">`, route `/_sysadmin` prévisible, pages `401`/`403` distinctives ou endpoint de santé verbeux.
6. **Requêtes sortantes du serveur :** vérifications externes de Constructs, pings IndexNow ou appels API partent depuis l'IP du serveur sauf désactivation.

## 2. Ordre de mise en ligne et liste de contrôle

Dès qu'une IP figure dans l'historique DNS, les journaux CT ou un en-tête mail, la seule solution propre consiste à migrer vers une nouvelle IP/VPS. Respectez cet ordre strict :

- [ ] **1.** Déployez un nouveau VPS doté d'une IP vierge jamais associée au domaine.
- [ ] **2.** Transférez les serveurs DNS du domaine chez Cloudflare **sans** créer d'enregistrement non proxifié.
- [ ] **3.** Configurez le pare-feu Cloud du fournisseur et la chaîne `DOCKER-USER` :
  - **Mode Tunnel :** fermez totalement les ports entrants `80`, `443`, `8080` (gardez uniquement SSH par clé ou VPN/Tailscale).
  - **Mode Proxy :** fermez `8080` et limitez `80`/`443` aux seules listes Cloudflare `ips-v4` et `ips-v6`.
- [ ] **4.** Définissez un `SIMPLECMS_SECRET` robuste, changez `SIMPLECMS_ADMIN_PATH` (par ex. `/_k9m2p7-console`) et activez `tunnel` ou `proxy` (`Caddyfile.cloudflare` + `X-Origin-Auth` + Origin CA).
- [ ] **5.** Démarrez SimpleCMS et terminez `/setup` immédiatement (`/setup` renvoie ensuite `404` à vie).
- [ ] **6.** Auditez depuis une machine externe avec `scripts/check-origin.sh`.

```bash
./scripts/check-origin.sh --ip=203.0.113.10 --domain=example.com
```

## 3. Pare-feu Cloud, DOCKER-USER et piège UFW

> **Avertissement UFW :** Docker insère directement des règles `NAT` et `FORWARD` (`DOCKER`, `PREROUTING`) dans `iptables`/`nftables`, **contournant la chaîne `INPUT` gérée par UFW**. Un port publié dans Compose reste accessible sur Internet même avec `ufw deny 443`.

Appliquez deux couches complémentaires :

1. **Pare-feu Cloud de l'hébergeur :** bloque le trafic indésirable avant l'interface réseau de la VM (SSH uniquement en mode `tunnel` ; plages IPv4/IPv6 Cloudflare + SSH en mode `proxy`).
2. **Chaîne iptables `DOCKER-USER` (pour le mode `proxy`) :**

```bash
iptables -F DOCKER-USER
iptables -A DOCKER-USER -m conntrack --ctstate ESTABLISHED,RELATED -j RETURN
iptables -A DOCKER-USER -i lo -j RETURN
for cidr in $(curl -fsSL https://www.cloudflare.com/ips-v4); do
  iptables -A DOCKER-USER -p tcp --dport 443 -s "$cidr" -j RETURN
done
iptables -A DOCKER-USER -i eth0 -j DROP
```

Remplacez `eth0` par votre interface externe (par ex. `ens3`) et appliquez l'équivalent `ip6tables` pour IPv6. Vérifiez les sockets et conteneurs actifs :

```bash
ss -tulpn | grep -E ':(80|443|8080)\b'
docker compose --profile tunnel ps
```

## 4. Que faire après une fuite d'IP

Si l'IP actuelle apparaît déjà dans les archives DNS, crt.sh ou Shodan :

1. Créez un nouveau VPS avec une IPv4/IPv6 vierge.
2. Exportez une sauvegarde complète `.zip` depuis `<ADMIN_PATH>/settings` (ou copiez le volume Docker `simplecms_data`).
3. Configurez le pare-feu, Tunnel/Origin Lock et Origin CA sur le nouveau VPS **avant** de basculer le DNS ou le tunnel.
4. Supprimez l'ancien VPS ou renouvelez son adresse IP.

## 5. Vecteurs de fuite et contre-mesures

| Vecteur de fuite | Mécanisme | Contre-mesure SimpleCMS / Infrastructure |
| :--- | :--- | :--- |
| **Scan direct HTTP/HTTPS par IP** | Sondage `:80`, `:443`, `:8080` | `OriginLockMiddleware` applique `Hijack+Close`, Caddy impose `@cf_only` + `abort`, pare-feu / `tunnel`. |
| **En-tête `CF-Ray` falsifié** | Client non fiable envoyant `CF-Ray` | Caddy supprime `X-Origin-Auth` entrant et injecte un jeton HKDF vérifié par `subtle.ConstantTimeCompare`. |
| **Courriel `MX` / `SPF`** | Serveur SMTP local ou `ip4:` dans SPF | Ne jamais héberger de SMTP sur le VPS web ; utiliser un relais externe sans IP d'origine dans le DNS. |
| **Sous-domaines nuage gris** | Enregistrements `mail.`, `ftp.`, `dev.` directs | Supprimer les enregistrements exposés ou les passer sous Proxy/Tunnel. |
| **Requêtes sortantes (Ping / SSRF)** | Healthchecks, IndexNow, API CF | `User-Agent` neutre `Mozilla/5.0`, redirections bloquées, option `SIMPLECMS_DISABLE_HEALTHCHECKS=true`. |
| **SSH et panneaux hébergeur** | Ports ouverts `22`, `8000`, `9090` | Déplacer SSH derrière VPN/Tailscale ou un port non standard ; désactiver les panneaux superflus. |

## 6. Réduction des empreintes du site

SimpleCMS efface automatiquement la signature technique tout en vous laissant personnaliser le reste :

- **Fourni par SimpleCMS :** suppression de `Server` et `X-Powered-By` ; `<meta name="generator">` désactivé par défaut ; `/api/health` limité au loopback (`{"status":"ok"}`) ; `404` banalisé sur `/metrics` sans jeton Bearer, sur `/setup` après installation et sur `/_sysadmin` lorsque `SIMPLECMS_ADMIN_PATH` est changé ; hachage Argon2id factice sur identifiant inconnu.
- **À votre charge :** changez le favicon/thème par défaut, personnalisez `SIMPLECMS_ADMIN_PATH` et évitez les clones identiques.

## 7. Anonymat du dépôt et de l'intégration continue

Pour maintenir un fork ou un dépôt de déploiement privé/public :

```bash
git config user.name "YourHandle"
git config user.email "ID+YourHandle@users.noreply.github.com"
gitleaks detect --source . --verbose --redact --config .gitleaks.toml
```

Vérifiez que `.env`, `*.db`, `certs/`, `*.pem` et `*.key` restent exclus par [`.gitignore`](../../.gitignore). Les contrôles [`.gitleaks.toml`](../../.gitleaks.toml) tournent automatiquement en CI.

## 8. Audits réguliers avec check-origin.sh

Lancez [`scripts/check-origin.sh`](../../scripts/check-origin.sh) **depuis une autre machine** (autre VPS ou client VPN) après toute modification réseau, Compose ou Caddy :

```bash
./scripts/check-origin.sh --ip=203.0.113.10 --domain=example.com
```

Un code `0` (`[OK]` partout) confirme qu'aucun port direct, en-tête `CF-*` falsifié ni enregistrement DNS ne trahit votre IP. Tout `[LEAK]` (code `1`) exige une correction immédiate du pare-feu et d'Origin Lock.

## 9. Limites honnêtes du modèle

Le masquage d'origine protège contre les scans publics et l'attribution tierce, mais pas contre les acteurs d'infrastructure :

1. **Hébergeur et centre de données :** connaissent le titulaire du compte, l'IP physique et observent les volumes chiffrés.
2. **Réseau Cloudflare :** voit votre IP d'origine (cible DNS ou Tunnel) et déchiffre le TLS en bordure.
3. **Corrélation temporelle et volumétrique :** un observateur dorsal peut corréler horodatages et tailles des téléversements ou flux SSE.
4. **Réquisitions légales :** les demandes officielles adressées à votre hébergeur ou à Cloudflare suivent leurs obligations légales.
