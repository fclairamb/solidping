---
sidebar_position: 1
title: Vue d'ensemble
---

# Configuration

SolidPing se configure principalement par des variables d'environnement. Toutes les variables d'environnement utilisent le préfixe `SP_`. La configuration suit une précédence hiérarchique : **variables d'environnement** > `config.local.yml` > `config.yml` > valeurs par défaut.

## Méthodes de configuration {#configuration-methods}

1. **Variables d'environnement** - Recommandé pour Docker et la production
2. **Fichier de configuration** - `config.yml` dans le répertoire de travail (avec `config.local.yml` pour les surcharges locales)
3. **Ligne de commande** - Certaines options peuvent être passées via des drapeaux CLI

## Référence rapide {#quick-reference}

### Variables essentielles {#essential-variables}

| Variable | Valeur par défaut | Description |
|----------|---------|-------------|
| `SP_DB_TYPE` | `sqlite` | Type de base de données : `postgres`, `sqlite`, `sqlite-memory` |
| `SP_DB_URL` | - | Chaîne de connexion PostgreSQL |
| `SP_DB_DIR` | `.` | Répertoire de la base de données SQLite |
| `SP_DB_RESET` | `false` | Réinitialiser la base de données au démarrage |
| `SP_SERVER_LISTEN` | `:4000` | Adresse et port du serveur |
| `SP_BASE_URL` | `http://localhost:4000` | URL publique où SolidPing est accessible |

### Organisation des URL {#url-layout}

Tout ce que SolidPing sert se trouve sous un petit nombre de chemins de premier niveau fixes :

| Chemin | Ce qu'il sert |
|---|---|
| `/d` | le tableau de bord des opérateurs |
| `/s` | les pages de statut publiques |
| `/docs` | une redirection permanente vers le site de documentation, docs.solidping.io |
| `/openapi`, `/openapi.yaml` | l'explorateur d'API interactif et son schéma |
| `/api` | l'API REST |
| `/metrics`, `/health` | l'endpoint de scraping Prometheus et la sonde de santé |

`/` redirige vers `/d/`.

:::note Les anciens liens continuent de fonctionner
Le tableau de bord et les pages de statut étaient auparavant servis à `/dash0` et
`/status0`. Les deux préfixes répondent par une redirection permanente (`301`) vers `/d` et
`/s`, en conservant le reste du chemin et la chaîne de requête, et continueront de
le faire — il n'y a pas de date de fin. Les favoris, les liens dans les anciens e-mails de
notification et tout ce que vous avez collé dans une conversation avant le changement arrivent toujours au
bon endroit.
:::

### Configuration du serveur {#server-configuration}

| Variable | Valeur par défaut | Description |
|----------|---------|-------------|
| `SP_SERVER_LISTEN` | `:4000` | Adresse d'écoute (par ex. `:4000`, `0.0.0.0:8080`) |
| `SP_SERVER_JOB_WORKER_NB` | `2` | Nombre maximal de tâches d'arrière-plan concurrentes (notifications, e-mails, agrégation). Peut aussi être défini depuis le tableau de bord (Serveur, Performance) ; la variable d'environnement a la précédence. `0` désactive les exécuteurs de tâches |
| `SP_SERVER_CHECK_WORKER_NB` | `25` | Nombre maximal de contrôles concurrents. Les exécuteurs inactifs coûtent quelques Ko chacun, donc une valeur plus élevée est peu coûteuse. Peut aussi être défini depuis le tableau de bord (Serveur, Performance) ; la variable d'environnement a la précédence. `0` désactive les exécuteurs de contrôles. Voir [Dimensionnement des workers](./worker-sizing.md) |
| `SP_SCHEDULING_REVIEW_APPLY_SPREAD` | `true` | La revue quotidienne de l'ordonnancement décale de quelques secondes les contrôles qui s'exécutent dans la même seconde, pour répartir la charge. `false` en fait une simulation : elle journalise les déplacements qu'elle ferait et n'écrit rien |
| `SP_SCHEDULING_REVIEW_PEAK_RATIO` | `1.5` | Une seconde est congestionnée lorsque sa charge de contrôles dépasse ce multiple de la moyenne |
| `SP_SCHEDULING_REVIEW_MAX_MOVES_PERCENT` | `2` | Au plus ce pourcentage des contrôles est déplacé par une revue quotidienne |
| `SP_SERVER_COMPRESSION` | `true` | Compresse en Gzip les réponses JSON, HTML, CSS, JS, SVG et XML/Atom/YAML au-delà de 1 Kio. SolidPing compresse ses propres réponses, donc aucune compression côté reverse proxy n'est nécessaire — l'activer malgré tout est sans danger, car une réponse qui porte déjà `Content-Encoding` passe inchangée |
| `SP_SHUTDOWN_TIMEOUT` | `30s` | Délai d'arrêt gracieux |
| `SP_EXIT_WITH_PARENT` | `false` | S'arrêter lorsque le processus qui a lancé SolidPing disparaît, au lieu d'être rattaché au PID 1. Pour les serveurs lancés par un harnais de test ou un script wrapper ; laissez-le désactivé sous un superviseur normal |
| `PORT` | - | Alternative à `SP_SERVER_LISTEN` (pour la compatibilité PaaS) |
| `SP_HEADERS_CSP_EXTRA_SOURCES` | - | Sources `Content-Security-Policy` supplémentaires, sous forme de groupes « directive source… » séparés par `;` (voir [En-têtes de sécurité](/configuration/security-headers#widening-the-policy)) |

### Domaines personnalisés et TLS {#custom-domains--tls}

| Variable | Valeur par défaut | Description |
|----------|---------|-------------|
| `SP_CUSTOM_DOMAIN_CNAME_TARGET` | hôte de `base_url` | Nom d'hôte vers lequel les clients pointent le `CNAME` de leur page de statut |
| `SP_CUSTOM_DOMAIN_CNAME_MODE` | `shared` | `shared` (cible simple) ou `token` (par page, `<token>.cname.<target>`) |
| `SP_ACME_ENABLED` | `false` | Terminer le TLS dans le serveur avec des certificats Let's Encrypt obtenus à la demande |
| `SP_ACME_EMAIL` | - | Contact du compte ACME — **requis** lorsque `SP_ACME_ENABLED=true` |
| `SP_ACME_CA_URL` | Let's Encrypt prod | URL du répertoire ACME (pointez vers LE staging pendant vos tests) |
| `SP_ACME_LISTEN_HTTP` | `:80` | Écouteur de défi HTTP-01 ; redirige tout le reste vers HTTPS |
| `SP_ACME_LISTEN_HTTPS` | `:443` | Écouteur TLS, alimentant le routage normal |
| `SP_ACME_FALLBACK_UPSTREAM_HTTPS` | - | `host:port` d'une seconde instance vers laquelle confier les connexions TLS à SNI inconnu |
| `SP_ACME_FALLBACK_UPSTREAM_HTTP` | - | Même saut suivant en clair sur `:80` (HTTP-01 pour les domaines de l'instance en aval) |
| `SP_ACME_FALLBACK_UPSTREAM_PROXY_PROTOCOL` | `true` | Envoyer un en-tête PROXY v2 avec le client d'origine vers ce saut suivant |
| `SP_ACME_PROXY_PROTOCOL` | `false` | Lire un préambule PROXY protocol (v1/v2) sur les deux écouteurs ACME — nécessaire derrière un TLS passthrough, qui n'a pas de `X-Forwarded-For` |
| `SP_ACME_PROXY_PROTOCOL_TRUSTED_CIDRS` | - | CIDR/IP séparés par des virgules dont l'en-tête PROXY est honoré ; les en-têtes venant d'ailleurs sont ignorés. **Requis** lorsque `SP_ACME_PROXY_PROTOCOL=true` (vide empêche le démarrage) |

Activer `SP_ACME_ENABLED` fait lier au processus deux ports supplémentaires et supprime
le besoin d'un reverse proxy terminant le TLS. Laissez-le désactivé pour garder le TLS à
votre propre bord. Voir [Domaines personnalisés](/features/custom-domains) pour la configuration complète.

SolidPing compresse aussi ses propres réponses (`SP_SERVER_COMPRESSION`, `true` par
défaut), donc aucun reverse proxy devant lui n'a besoin de le faire — activer
la compression côté proxy malgré tout est sans danger, car une réponse qui porte déjà
`Content-Encoding` passe inchangée.

### Workers distribués {#distributed-workers}

| Variable | Valeur par défaut | Description |
|----------|---------|-------------|
| `SP_NODE_ROLE` | `all` | Rôle du nœud : `all`, `api`, `jobs`, `checks`, `agent` — ou une combinaison séparée par des virgules de `api`, `jobs` et `checks` (`api,jobs`) |
| `SP_NODE_REGION` | - | Région du worker (requise lorsque le rôle inclut `checks`) |
| `SP_NODE_NAME` | nom d'hôte | Identité du worker (`workers.slug` et `workers.name`) — remplace le nom d'hôte de l'OS |
| `SP_REGIONS` | - | Définitions d'affichage des régions, sous forme de liste JSON de `{slug, emoji, name}` |
| `SP_CHECKERS_LEASE_MARGIN` | `30s` | Marge sur le bail d'une tâche de contrôle, qui dure `max(period, check timeout)` plus cette marge. Augmentez-la (par ex. `2m`) sur une région de vérification loin de sa base de données, afin qu'une exécution lente ne soit pas re-claimée et exécutée deux fois par un pair |

Utilisez `SP_NODE_ROLE` pour exécuter SolidPing dans une configuration distribuée :
- `all` - Nœud unique exécutant tout (défaut)
- `api` - Sert uniquement l'API et le tableau de bord
- `jobs` - Exécute uniquement les tâches d'arrière-plan (ordonnancement, nettoyage)
- `checks` - Exécute uniquement les health checks (mode worker)
- `agent` - Exécute les health checks sans accès à la base de données, via une connexion sortante vers un serveur SolidPing (voir [Nœuds agent](#agent-nodes))

`api`, `jobs` et `checks` peuvent aussi être **combinés** en une seule valeur, sous forme
de liste séparée par des virgules :

```bash
SP_NODE_ROLE=api,jobs
```

Ce nœud sert l'API/le tableau de bord et traite les tâches d'arrière-plan, mais n'exécute aucun
exécuteur de contrôles — les contrôles sont laissés à des nœuds `SP_NODE_ROLE=checks` séparés.
C'est ce que vous voulez lorsque les workers de contrôles ont besoin d'une configuration réseau que
le nœud exposé au public ne doit pas avoir : sur un cluster Kubernetes mono-pile (IPv4 uniquement),
les workers de contrôles ont besoin de `hostNetwork: true` pour atteindre des cibles IPv6 uniquement, et
placer le pod qui sert votre tableau de bord dans le namespace réseau de l'hôte est un
changement bien plus sensible que de le faire pour un worker réservé aux contrôles. Exécutez le pod
principal en `api,jobs` et ajoutez un Deployment `hostNetwork` réservé aux contrôles par région.

Règles :

- `all` et `agent` sont des modes de nœud entier et ne peuvent être combinés avec rien —
  `all` signifie déjà api + jobs + checks.
- Un rôle listé deux fois, un rôle inconnu ou une entrée vide (`api,`) **interrompt
  le démarrage** avec un message nommant la valeur fautive. Une coquille ne désactive jamais
  silencieusement un sous-système.
- `SP_NODE_REGION` est requis dès que `checks` figure dans la liste.
- Chaque écriture à valeur unique conserve son comportement historique exact, si bien que les
  déploiements existants n'ont rien à changer.
- Un nœud dont les rôles ne servent aucune API (`checks`, `jobs`, `checks,jobs`) répond quand même
  à `GET /api/mgmt/health` sur `127.0.0.1`, au port de
  `SP_SERVER_LISTEN`, pour que `solidping healthcheck` fonctionne aussi comme healthcheck de
  conteneur ou liveness probe. Il répond 503 lorsque le schéma de la base de données
  a disparu. Rien d'autre n'est servi, et rien n'est exposé hors de l'hôte.

`SP_NODE_NAME` fixe l'identité sous laquelle un nœud s'enregistre. Par défaut, le slug
est le nom d'hôte de l'OS, en minuscules et tronqué à 15 caractères, et il doit correspondre à
`^[a-z0-9][a-z0-9-]{2,20}$` (un chiffre en tête est accepté, donc le nom d'hôte hexadécimal
par défaut des conteneurs Docker fonctionne tel quel). L'enregistrement est un upsert sur ce slug ; définissez donc
`SP_NODE_NAME` chaque fois que le nom d'hôte n'est pas stable, pas unique sur ses
15 premiers caractères, ou non conforme au slug :

```bash
SP_NODE_NAME=solidping-eu2
```

Le worker d'un nœud resté silencieux pendant 7 jours est supprimé, avec ses contrôles
internes : c'est ce qu'un conteneur recréé laisse derrière lui sous son ancien
ID de conteneur. Un nœud qui revient plus tard s'enregistre à nouveau.

Deux cas où c'est requis plutôt qu'agréable :

- **Kubernetes avec `hostNetwork: true`.** Le pod partage le namespace UTS
  de l'hôte, donc `spec.hostname` est ignoré et le conteneur voit le nom du nœud —
  généralement pointé (`eu2.example.com`), ce que le motif de slug
  refuse. C'est la configuration dont vous avez besoin pour donner aux workers de contrôles la pile IPv6
  du nœud sur un cluster mono-pile (IPv4 uniquement), afin qu'une cible IPv6 uniquement puisse
  être contrôlée.
- **Noms de pod qui entrent en collision sur les 15 premiers caractères.** Des noms générés par un Deployment
  tels que `solidping-checks-eu2-…` et `solidping-checks-us1-…` sont tous deux tronqués
  à `solidping-check`, et les deux workers partagent alors silencieusement une même ligne
  `workers`. Un nom d'hôte tronqué journalise un WARN nommant le slug résultant,
  une fois par processus. Ce n'est un WARN que lorsqu'un autre nœud peut partager la
  base de données (un rôle autre que `all`, ou un Postgres externe). Un nœud `all`
  unique sur SQLite le journalise en DEBUG, car aucun autre worker ne peut prendre son slug.

Un slug effectif invalide (surcharge ou dérivé du nom d'hôte) interrompt le démarrage avec un
message nommant la valeur fautive, plutôt que d'échouer plus tard sur la contrainte en
base de données.

`SP_REGIONS` nomme vos régions de manière déclarative : le tableau de bord affiche
`{emoji} {name}` partout où une région apparaît (formulaire de contrôle, résultats, charge des
workers), avec repli sur le slug brut pour les régions non définies. Définissez-le sur le
serveur principal ; il alimente le paramètre système `regions` au démarrage :

```bash
SP_REGIONS='[{"slug": "default", "emoji": "🇪🇺", "name": "EU1 (default)"}, {"slug": "us-1", "emoji": "🇺🇸", "name": "US1"}]'
```

Lorsqu'il n'est pas défini, le paramètre stocké (ou la région `default` intégrée) est
utilisé, si bien que les modifications faites via l'API sont conservées entre les redémarrages.

Un super administrateur peut aussi modifier la liste des régions dans le tableau de bord, sous
**Server → Regions**. La page montre l'état de chaque région, les workers et agents système qui
la desservent, ainsi que les contrôles et tâches qui en dépendent. Elle définit aussi les
**régions par défaut du système** : là où s'exécutent les nouveaux contrôles lorsque leur
organisation n'a pas de régions par défaut propres (toutes les régions si aucune n'est définie).
Une région encore utilisée par des contrôles, des tâches ou des workers actifs ne peut pas y être
supprimée. Tant que `SP_REGIONS` est défini, les changements faits sur cette page durent jusqu'au
prochain redémarrage, et la page l'indique.

Chaque administrateur d'organisation choisit les régions par défaut de son organisation, régions
cloud comme emplacements privés, sous **Organization → Settings → Default regions**. Les contrôles
existants conservent leurs régions.

### Nœuds agent {#agent-nodes}

`SP_NODE_ROLE=agent` exécute le même binaire en tant qu'agent. Un agent exécute des contrôles
comme un nœud `checks`, mais il n'a ni base de données, ni migrations, ni serveur HTTP :
il ouvre un WebSocket sortant vers un serveur SolidPing, claim des tâches de contrôle et
renvoie les résultats. Utilisez-le là où un nœud ne peut pas, ou ne doit pas, atteindre la
base de données : dans un réseau privé (une [localisation privée](/features/private-locations)),
ou dans une région distante.

| Variable | Valeur par défaut | Description |
|----------|---------|-------------|
| `SP_NODE_ROLE` | `all` | Définir à `agent`. Implicite lorsque `SP_AGENT_ENROLLMENT_TOKEN` ou `SP_AGENT_KEYS` est défini et qu'aucun rôle n'est donné |
| `SP_AGENT_SERVER_URL` | `https://solidping.io` | URL de base du serveur SolidPing auquel l'agent se connecte. Une URL `http://` en clair est refusée, sauf pour `localhost`, sauf si `SP_AGENT_ALLOW_INSECURE_SERVER=true` |
| `SP_AGENT_ENROLLMENT_TOKEN` | - | Jeton `spe_` à usage unique, créé sur la localisation dans le tableau de bord. Seulement nécessaire au premier lancement |
| `SP_AGENT_KEYS_FILE` | `/data/agent-keys.json` | Où l'agent conserve l'identité qu'il génère à l'enrôlement. Persistez-la (un volume), sinon l'agent doit s'enrôler à nouveau |
| `SP_AGENT_KEYS` | - | La même identité sous forme de valeur base64, pour les déploiements configurés uniquement par variables d'environnement (l'emporte sur le fichier) |
| `SP_AGENT_NAME` | nom d'hôte | Nom d'affichage montré dans le tableau de bord |

```bash
SP_NODE_ROLE=agent
SP_AGENT_SERVER_URL=https://monitoring.example.com
SP_AGENT_ENROLLMENT_TOKEN=spe_...
```

La même chose dans `config.yml` :

```yaml
node:
  role: agent
agent:
  server_url: https://monitoring.example.com
  enrollment_token: spe_...
```

Ce qui diffère des autres rôles :

- `agent` ne peut pas être combiné avec un autre rôle.
- Les réglages de base de données (`SP_DB_*`) ne sont pas utilisés.
- `SP_NODE_REGION` n'est pas utilisé : l'agent sert la localisation pour laquelle son jeton
  d'enrôlement a été créé.
- `SP_NODE_NAME` fixe toujours l'identité du worker, voir ci-dessus.
- Les contrôles peuvent atteindre des adresses privées par défaut (`SP_EGRESS_ALLOW_PRIVATE`,
  voir [Politique d'egress](/configuration/egress-policy)).

La procédure complète (création d'une localisation, enrôlement, exemples Docker et Kubernetes)
et toutes les variables `SP_AGENT_*` sont dans
[Localisations privées et agents](/features/private-locations#environment-variables).

### Types de contrôles {#check-types}

| Variable | Valeur par défaut | Description |
|----------|---------|-------------|
| `SP_CHECKERS_ENABLED` | - | Identifiants de types de contrôles séparés par des virgules : une allowlist. Vide (défaut) signifie tous les types. C'est aussi le paramètre système `checkers.enabled`, modifiable à l'exécution depuis les réglages admin (la variable d'environnement l'emporte). Un type hors de la liste est rejeté par l'API (`VALIDATION_ERROR`) sauf si chaque région du contrôle est une localisation privée, dont l'agent lit sa propre configuration. Les identifiants inconnus sont ignorés avec un avertissement au démarrage. Clé YAML `checkers.enabled` |
| `SP_CHECKERS_DISABLED` | - | Identifiants de types de contrôles séparés par des virgules : une blocklist, appliquée après `SP_CHECKERS_ENABLED`. Mêmes règles que ci-dessus (paramètre système `checkers.disabled`, modifiable à l'exécution, la variable d'environnement l'emporte, l'API les rejette sauf sur les localisations privées). Les contrôles existants d'un type désactivé ensuite sont conservés mais cessent de s'exécuter, et ne peuvent pas être réédités vers des régions partagées. Clé YAML `checkers.disabled` |
| `SP_CHECKERS_BROWSER_CDP_URL` | - | Endpoint Chrome headless (CDP) distant pour les [contrôles navigateur](/features/check-types#browser), par ex. `ws://browser:9222`. Requis en conteneur — l'image n'embarque aucun navigateur |
| `SP_CHECKERS_BROWSER_CHROME_PATH` | - | Binaire Chrome/Chromium local utilisé lorsqu'aucune URL CDP n'est définie. Vide signifie « sonder les noms habituels » ; rien n'est jamais téléchargé |
| `SP_CHECKERS_BROWSER_NO_SANDBOX` | `false` | Démarrer le Chrome local (aucune URL CDP définie) avec `--no-sandbox`. Laissez-le désactivé : le sandbox empêche un exploit de renderer servi par une page contrôlée d'atteindre l'utilisateur SolidPing, sa base de données et sa clé de chiffrement. Uniquement pour un conteneur qui ne peut pas donner de sandbox à Chrome et où tout auteur de contrôle est de confiance. L'image `-chrome` n'en a pas besoin. Clé YAML `checkers.browser.no_sandbox`. Voir [Contrôles navigateur](/features/check-types#browser) |
| `SP_CHECK_ENV_ALLOWLIST` | - | Noms de variables d'environnement séparés par des virgules qu'une référence `${env:NAME}` d'un contrôle peut lire sur ce processus, par ex. `SP_ACME_API_TOKEN,SP_ACME_DB_PASSWORD`. Vide (défaut) signifie que `${env:}` ne résout rien. Chaque agent de localisation privée lit la sienne. Voir [Secrets : paramètres et références](/cli#secrets-parameters-and-references) |
| `SP_CHECKERS_UNIX_SOCKET_PATHS` | - | Sockets Unix séparés par des virgules auxquels les contrôles de ce processus peuvent se connecter : chemins de socket exacts, ou préfixes de répertoire terminés par `/`, par ex. `/run/app/,/var/run/postgresql/`. Vide (défaut) désactive les cibles socket. Chaque agent de localisation privée lit les siens. Clé YAML `checkers.unix_socket_paths`. Ne listez jamais `/var/run/docker.sock` ou `/run/` : cela donnerait à tout auteur de contrôle root sur l'hôte. Voir [Sockets Unix](/features/check-types#unix-sockets) |
| `SP_CHECKERS_DOCKER_SOCKET_PATHS` | `/var/run/docker.sock,/run/docker.sock` | Sockets Unix séparés par des virgules qu'un hôte `unix://` d'un contrôle docker (et un endpoint de découverte de conteneurs) peut nommer sur ce processus, avec les règles de `SP_CHECKERS_UNIX_SOCKET_PATHS` (chemins exacts, ou préfixes de répertoire terminés par `/`). Définissez-le vide pour refuser tout hôte docker `unix://`. Ajoutez `/run/user/<uid>/docker.sock` pour Docker rootless, `/run/podman/podman.sock` ou `/run/user/<uid>/podman/podman.sock` pour Podman. Chaque agent de localisation privée lit les siens. Clé YAML `checkers.docker_socket_paths`. Voir [Docker](/features/check-types#docker) |
| `SP_K8S_ALLOW_IN_CLUSTER` | `false` | Autoriser une connexion de cluster Kubernetes à utiliser le mode in-cluster, c'est-à-dire s'authentifier avec le jeton de service-account monté dans le propre pod de SolidPing. Désactivé par défaut : sinon un membre pourrait pointer une connexion vers le propre cluster du serveur. Auto-hébergé uniquement. Voir [Connexion de cluster](/features/check-types#cluster-connection) |
| `SP_EGRESS_ALLOW_PRIVATE` | dérivé | Autoriser les contrôles de ce processus à atteindre des adresses non publiques (loopback, RFC 1918, link-local, métadonnées cloud…). Non défini : autorisé en auto-hébergé et sur les agents, refusé sur les workers partagés du SaaS. Voir [Politique d'egress](/configuration/egress-policy) |
| `HTTP_PROXY` / `HTTPS_PROXY` / `NO_PROXY` | - | Proxy HTTP sortant pour les contrôles HTTP, WebSocket, JavaScript, RDAP et navigateur, identifiants dans l'URL. Ignoré par les contrôles sous une politique d'egress contraignante. Voir [Proxy HTTP sortant](/configuration/outbound-proxy) |
| `SP_TOOLS_ENABLED` | `false` | Activer l'endpoint anonyme `POST /api/v1/tools/run`, qui exécute une fois un contrôle `http`, `ssl`, `dns` ou `tcp` pour un visiteur (les outils publics de www.solidping.io). C'est aussi le paramètre système `tools.enabled`. Il refuse toujours les cibles privées, quoi que dise `SP_EGRESS_ALLOW_PRIVATE`. Limites : 10 exécutions par minute et 100 par jour par IP, 16 en vol, résultats mis en cache 60 s |
| `SP_PLUGINS_DIR` | - | Répertoire des plugins de contrôles : un dossier par plugin, chacun avec un `manifest.json` déclarant les types de contrôles `x-`. Non défini désactive les plugins. Chaque agent de localisation privée lit le sien. Voir [Plugins de contrôles](/features/plugins) |
| `SP_TOOLS_DENIED_HOSTS` | - | Noms d'hôtes séparés par des virgules que l'endpoint tools refuse, sous-domaines inclus, en plus de l'hôte de l'URL de base de l'instance et de l'hôte de la documentation, par ex. `solidping.io` |

### Intégrations {#integrations}

| Variable | Valeur par défaut | Description |
|----------|---------|-------------|
| `SP_INTEGRATIONS_ENABLED` | - | Identifiants de types d'intégrations (connexions) séparés par des virgules : une allowlist. Vide (défaut) signifie tous les types. C'est aussi le paramètre système `integrations.enabled`, modifiable à l'exécution depuis les réglages admin (la variable d'environnement l'emporte) |
| `SP_INTEGRATIONS_DISABLED` | - | Identifiants de types d'intégrations séparés par des virgules : une blocklist, appliquée après `SP_INTEGRATIONS_ENABLED`. C'est aussi le paramètre système `integrations.disabled`. Clé YAML `integrations.disabled` |

Les identifiants de types sont `slack`, `slack-webhook`, `discord`, `webhook`, `email`, `googlechat`, `mattermost`,
`msteams`, `msteams-bot`, `telegram-bot`, `ntfy`, `gotify`, `waha`, `matrix`, `zulip`, `pagerduty`, `a2a`,
`pushover`, `twilio`, `smsfactor`, `freebox`, `webpush`, `kubernetes`, `otlp-logs` et `syslog`. Créer, mettre à jour ou tester une connexion
d'un type interdit renvoie `VALIDATION_ERROR` ; les connexions existantes restent listées (marquées
`disabledReason: "server"`, affichées comme « Disabled on this server » dans le tableau de bord) et peuvent être supprimées, mais
elles cessent d'envoyer : leurs tâches de notification se terminent par une erreur permanente et une ligne de log, sans nouvelle tentative.
Les connexions existantes d'un type interdit cessent d'envoyer, et les connexions de sources de données `freebox` et `kubernetes` cessent
d'être utilisées par leurs contrôles.
Le tableau de bord lit la liste résolue depuis `GET /api/v1/config` (`integrations.disabledTypes`).

```yaml
integrations:
  disabled: [telegram-bot]
```

### Journalisation {#logging}

| Variable | Valeur par défaut | Description |
|----------|---------|-------------|
| `SP_LOG_LEVEL` | `info` | Niveau de log : `debug`, `info`, `warn`, `error` |
| `LOG_LEVEL` | - | Repli pour `SP_LOG_LEVEL`, utilisé lorsque `SP_LOG_LEVEL` n'est pas défini |
| `SP_LOG_FORMAT` | `auto` | Format de sortie : `auto`, `text` (logfmt clé=valeur), `json` (un objet par enregistrement, pour les collecteurs de logs), `pretty` (colorisé, pour les humains) |
| `NO_COLOR` | - | Définir à une valeur quelconque pour désactiver la sortie colorisée ([no-color.org](https://no-color.org/)) |
| `FORCE_COLOR` | - | Définir à une valeur quelconque pour forcer la sortie colorisée lorsqu'aucun terminal ni conteneur n'est détecté |

`auto` choisit le format au démarrage du serveur :

- `json` sur Kubernetes (`KUBERNETES_SERVICE_HOST` est défini). Le chart Helm définit aussi `SP_LOG_FORMAT=json` explicitement.
- `pretty` lorsque la sortie est un terminal, ou dans un conteneur Docker ou Podman (`/.dockerenv` ou `/run/.containerenv` existe), pour que `docker logs` reste lisible.
- `text` sinon.

Si vous expédiez les logs Docker vers un collecteur, définissez `SP_LOG_FORMAT=json`.

`pretty` est colorisé sur un terminal et dans un conteneur. Une coquille dans `SP_LOG_FORMAT` retombe sur `auto`.

### Authentification {#authentication}

| Variable | Valeur par défaut | Description |
|----------|---------|-------------|
| `SP_AUTH_JWT_SECRET` | généré automatiquement | Secret de signature JWT ; laissez-le vide pour qu'il soit généré et stocké dans la base de données — voir [Configuration JWT](/configuration/authentication#jwt-configuration) |
| `SP_AUTH_REGISTRATION_EMAIL_PATTERN` | - | Restreindre l'inscription par regex d'e-mail |
| `SP_AUTH_REGISTRATION_MAX_PENDING_PER_IP` | `0` (`10` en mode SaaS) | Inscriptions non confirmées autorisées par IP cliente sur 24 heures, plus au plus une inscription par minute ; `0` pour aucune limite — voir [Limiter les inscriptions non confirmées par IP](/configuration/authentication#limiting-unconfirmed-sign-ups-per-ip) |
| `SP_AUTH_AUTO_PERSONAL_ORG` | `true` en mode SaaS, sinon `false` | Créer une organisation personnelle pour un utilisateur qui se connecte sans en appartenir à aucune — voir [Inscription et organisations](/configuration/authentication#sign-up-and-organizations) |
| `SP_AUTH_PASSWORD_ALGORITHM` | `argon2id` | Algorithme de hachage des mots de passe (`argon2id` ou `bcrypt`) — voir [Hachage des mots de passe](/configuration/authentication#password-hashing) pour les paramètres de coût |

### Fournisseurs OAuth {#oauth-providers}

Définissez à la fois `_CLIENT_ID` et `_CLIENT_SECRET` pour activer chaque fournisseur :

| Fournisseur | Variables |
|----------|-----------|
| Google | `SP_GOOGLE_CLIENT_ID`, `SP_GOOGLE_CLIENT_SECRET` |
| GitHub | `SP_GITHUB_CLIENT_ID`, `SP_GITHUB_CLIENT_SECRET` |
| GitLab | `SP_GITLAB_CLIENT_ID`, `SP_GITLAB_CLIENT_SECRET` |
| Microsoft | `SP_MICROSOFT_CLIENT_ID`, `SP_MICROSOFT_CLIENT_SECRET`, `SP_MICROSOFT_TENANT_ID` (défaut `common`) |
| Slack | `SP_SLACK_CLIENT_ID`, `SP_SLACK_CLIENT_SECRET` |
| Discord | `SP_DISCORD_ENABLED`, `SP_DISCORD_CLIENT_ID`, `SP_DISCORD_CLIENT_SECRET` |

Les utilisateurs peuvent aussi activer l'authentification à deux facteurs TOTP sur leur compte. Voir [Authentification](/configuration/authentication) pour les détails.

### Mode d'exécution {#run-mode}

| Variable | Valeur par défaut | Description |
|----------|---------|-------------|
| `SP_RUN_MODE` | - | Mode d'exécution : `test` (données de test), `demo` |
| `SP_SAMPLE_CHECKS` | `true` | `false` démarre une installation neuve avec une organisation par défaut vide, sans les contrôles d'exemple (ils atteignent Google, Cloudflare, GitHub et solidping.io). Lu uniquement au premier démarrage : le changer ensuite ne supprime ni n'ajoute de contrôles. Les modes d'exécution `test` et `demo` seedent toujours leurs données. Voir [Contrôles d'exemple](../features/sample-checks.md). |

### Démo publique en direct {#public-live-demo}

Une organisation de démo partagée et en lecture seule, optionnelle, dans laquelle tout le
monde peut se connecter depuis la page de login — un vrai compte sur une vraie instance, pas une
simulation. Elle est **désactivée par défaut**, si bien qu'une installation auto-hébergée n'est
pas affectée tant que vous ne l'activez pas.

| Variable | Valeur par défaut | Description |
|----------|---------|-------------|
| `SP_DEMO_ENABLED` | `false` | Créer l'organisation, l'utilisateur et le catalogue de contrôles de démo, et les annoncer sur `/api/v1/config` |
| `SP_DEMO_ORG_SLUG` | `demo` | Le slug de l'organisation de démo |
| `SP_DEMO_EMAIL` | `demo@solidping.io` | L'adresse du compte de démo |
| `SP_DEMO_PASSWORD` | `demo` | Le mot de passe du compte de démo — **public par conception**, servi sur `/api/v1/config` et montré sur la page de login. Ne réutilisez jamais un vrai |
| `SP_DEMO_CHECK_TTL` | `1h` | Durée de survie d'un contrôle créé par un visiteur avant qu'il ne soit nettoyé |
| `SP_DEMO_CLEANUP_INTERVAL` | `30m` | Fréquence d'exécution de la tâche de nettoyage |

Une session de démo peut créer un contrôle et éditer ou supprimer **le sien** ; toute autre
écriture est refusée avec `403 DEMO_READ_ONLY`, et le catalogue seedé est
intouchable.

Les mêmes règles s'appliquent via [MCP](/features/mcp). Une session de démo peut
connecter un agent, compléter le handshake, lister les outils et appeler chaque outil de
lecture. Parmi les outils de mutation, elle peut appeler `create_check`, `update_check` et
`delete_check`, uniquement sur ses propres contrôles. Tout autre outil de mutation répond une
erreur JSON-RPC avec le code `-32002`, le même message que le refus REST, et
`data.code` défini à `DEMO_READ_ONLY`.

#### Liens profonds vers la démo {#deep-linking-into-the-demo}

| Lien | |
|---|---|
| `https://solidping.io/demo` | **le lien canonique** — utilisez-le dans vos supports marketing, la doc et les e-mails. Un raccourci d'un mot qui n'existe que lorsque `demo.enabled` est activé |
| `https://solidping.io/d/login?demo=true` | l'adresse vers laquelle le raccourci redirige |
| `https://solidping.io/d/?demo=true` | la racine du tableau de bord |
| `https://solidping.io/d/orgs/<any-org>/login?demo=true` | la page de login de n'importe quelle organisation |
| `https://solidping.io/d/orgs/<any-org>?demo=true` | le tableau de bord de n'importe quelle organisation |

Ajoutez `?demo=true` (ou `?demo=1`) à l'un des quatre derniers et le visiteur est
connecté à la démo au chargement, sans formulaire de login ni clic. L'
organisation nommée dans le chemin est sans importance : le drapeau connecte toujours à
l'organisation de démo configurée. Il **l'emporte aussi sur une session que le visiteur
détient déjà** — suivre le lien depuis votre propre organisation vous place dans la
démo, et le suivre alors que vous y êtes déjà vous y emmène simplement sans vous
reconnecter. Remplacez `solidping.io` par votre propre hôte sur une installation
auto-hébergée.

### Chiffrement {#encryption}

| Variable | Valeur par défaut | Description |
|----------|---------|-------------|
| `SP_ENCRYPTION_MASTER_KEY` | - | Clé de 32 octets encodée en base64 pour le chiffrement des identifiants au repos |
| `SP_ENCRYPTION_MASTER_KEY_FILE` | - | Chemin d'un fichier contenant la clé maître base64 |
| `SP_ENCRYPTION_AUTO_MIGRATE` | `true` | Chiffrer les identifiants en clair existants au démarrage |
| `SP_ENCRYPTION_GENERATE_KEY` | `false` | Générer `SP_ENCRYPTION_MASTER_KEY_FILE` au premier démarrage s'il n'existe pas |

Voir [Sécurité et chiffrement](/configuration/security) pour le guide complet — chiffrement des identifiants, et pourquoi les refresh tokens, jetons d'API et liens à usage unique ne sont stockés que sous forme de hachés.

### Stockage de fichiers {#file-storage}

| Variable | Valeur par défaut | Description |
|----------|---------|-------------|
| `SP_FILESTORAGE_TYPE` | `local` | Backend : `local` ou `s3` |
| `SP_FILESTORAGE_LOCAL_ROOT` | `./data/files` | Racine du backend local — doit être un volume monté en conteneur, sinon les téléversements sont perdus au prochain redémarrage |
| `SP_FILESTORAGE_S3_BUCKET` | - | Nom du bucket S3 (requis lorsque `SP_FILESTORAGE_TYPE=s3`) |
| `SP_FILESTORAGE_S3_REGION` | - | Région S3 — requise par le SDK même pour les magasins qui l'ignorent |
| `SP_FILESTORAGE_S3_ENDPOINT` | - | Endpoint personnalisé pour les magasins compatibles S3 (MinIO, OVHcloud, …). Vide = AWS S3 |

Voir [Stockage de fichiers](/configuration/file-storage) pour le guide complet des backends,
la résolution des identifiants S3 et des exemples concrets.

`SP_ARCHIVE_ENABLED=true` archive aussi dans ce stockage les résultats supprimés par
l'agrégation, sous forme de fichiers Vortex : voir [Archive des résultats](/configuration/result-archive).

### Analytique produit {#product-analytics}

L'analytique est **désactivée par défaut** — sans clé d'API de projet définie, le serveur
n'envoie rien et le tableau de bord ne charge aucun code d'analytique.

| Variable | Valeur par défaut | Description |
|----------|---------|-------------|
| `SP_POSTHOG_PROJECT_API_KEY` | - | Clé navigateur PostHog publique `phc_…`. Vide = analytique entièrement désactivée |
| `SP_POSTHOG_HOST` | – (proxy first-party) | Endpoint d'ingestion PostHog. Vide : le tableau de bord capture via le proxy first-party intégré, qui transfère vers `https://eu.i.posthog.com` |
| `SP_POSTHOG_PERSONAL_API_KEY` | - | Clé côté serveur optionnelle (stockée comme secret, jamais envoyée au navigateur) |
| `SP_POSTHOG_ENABLED` | `true` | Interrupteur général — n'active jamais rien seul |
| `SP_POSTHOG_REQUIRE_CONSENT` | `true` | Demander à chaque visiteur du tableau de bord avant de charger PostHog. `false` saute la bannière de consentement (DNT/GPC et retrait du profil restent honorés) |

Voir [Analytique produit](/configuration/analytics) pour savoir exactement ce qui est envoyé ou non.

### Ping d'utilisation anonyme {#anonymous-usage-ping}

Les builds de version envoient un ping d'utilisation anonyme par jour. Il est **activé par
défaut**.

| Variable | Valeur par défaut | Description |
|----------|---------|-------------|
| `SP_I_USE_BUT_DONT_WANT_TO_HELP` | - | `true` désactive le ping. Une valeur qui n'est pas un booléen le désactive aussi |
| `SP_USAGE_URL` | `https://usage.solidping.io/v1/solidping/pings` | Où le ping est envoyé |

Voir [Ping d'utilisation](/configuration/usage-ping) pour savoir exactement ce qui est envoyé ou non.

### Incitations à étoiler sur GitHub {#github-star-nudges}

SolidPing invite discrètement les utilisateurs à étoiler le dépôt GitHub : un lien dans la
barre latérale du tableau de bord, un prompt unique sur l'accueil du tableau de bord, une ligne de log au
démarrage et une ligne CLI après `sp auth login`. Rien n'est récompensé.

| Variable | Valeur par défaut | Description |
|----------|---------|-------------|
| `SP_APP_STARPROMPT` | `true` | Définir à `false` pour masquer le lien de la barre latérale et le prompt, et rendre muettes les lignes de log et CLI |
| `SP_APP_ACQUISITIONPROMPT` | `true` | Demande une fois, après le premier contrôle, comment l'utilisateur a connu SolidPing. Chaque utilisateur est interrogé en mode SaaS, admins d'organisation seulement sur une instance auto-hébergée. La réponse, un texte libre optionnel et l'e-mail de l'utilisateur sont envoyés depuis le navigateur vers `https://contact.solidping.io`, jamais vers l'adresse de l'instance. Définir à `false` pour ne jamais demander |

### Observabilité {#observability}

| Variable | Valeur par défaut | Description |
|----------|---------|-------------|
| `SP_PROMETHEUS_ENABLED` | `true` | Interrupteur général de l'endpoint `/metrics` Prometheus |
| `SP_PROMETHEUS_PATH` | `/metrics` | Chemin de l'endpoint de métriques |
| `SP_METRICS_SCRAPE_TOKEN` | - | Jeton Bearer requis pour scraper `/metrics` ; non défini signifie 404 (voir [Observabilité](/features/observability#prometheus-metrics)) |
| `SP_SENTRY_DSN` | - | DSN Sentry pour le suivi des erreurs |
| `SP_OTEL_ENABLED` | `false` | Activer l'export OpenTelemetry |
| `SP_OTEL_ENDPOINT` | - | Endpoint du collecteur OTLP |
| `SP_OTEL_AUDIT_ENABLED` | `false` | Depuis la v0.70. Envoyer les événements d'audit de toutes les organisations comme logs OTLP ; exige `SP_OTEL_ENABLED` |
| `SP_OTEL_AUDIT_CATEGORIES` | l'ensemble par défaut | Depuis la v0.70. Catégories d'audit de ce flux, séparées par des virgules |

Voir [Observabilité](/features/observability) pour les détails Sentry et OpenTelemetry.

### Flux d'audit du serveur {#server-wide-audit-streams}

*Depuis la v0.70.* Les événements d'audit de toutes les organisations vers un collecteur de l'opérateur.
Détails, garanties et confidentialité : [Journal d'audit](/features/audit-log#for-the-whole-server-self-hosted).

| Variable | Défaut | Description |
|----------|--------|-------------|
| `SP_AUDIT_SYSLOG_HOST` | - | Récepteur syslog. Le renseigner active le flux syslog du serveur |
| `SP_AUDIT_SYSLOG_PORT` | 6514 en TLS, 514 sinon | Port du récepteur |
| `SP_AUDIT_SYSLOG_TRANSPORT` | tls | `tls` ou `tcp` |
| `SP_AUDIT_SYSLOG_CA_FILE` | racines du système | Fichier PEM des certificats d'autorité |
| `SP_AUDIT_SYSLOG_CLIENT_CERT_FILE` | - | Certificat client PEM, pour le TLS mutuel |
| `SP_AUDIT_SYSLOG_CLIENT_KEY_FILE` | - | Clé client PEM, pour le TLS mutuel |
| `SP_AUDIT_SYSLOG_SERVER_NAME` | l'hôte | Nom vérifié dans le certificat du récepteur |
| `SP_AUDIT_SYSLOG_FRAMING` | octet-counting | ou `newline` |
| `SP_AUDIT_SYSLOG_FACILITY` | logaudit | Nom ou numéro de facility (0 à 23) |
| `SP_AUDIT_SYSLOG_APP_NAME` | solidping | APP-NAME RFC 5424 |
| `SP_AUDIT_SYSLOG_HOSTNAME` | hôte de l'URL de base | HOSTNAME RFC 5424 |
| `SP_AUDIT_SYSLOG_CATEGORIES` | l'ensemble par défaut | Catégories d'audit séparées par des virgules |

### Mémoire à l'exécution {#runtime-memory}

Garde-fous de mémoire du runtime Go. Une variable d'environnement native `GOMEMLIMIT` ou `GOGC`
l'emporte toujours sur ceux-ci.

| Variable | Valeur par défaut | Description |
|----------|---------|-------------|
| `SP_RUNTIME_MEMORY_LIMIT` | - | Plafond souple du heap Go (`GOMEMLIMIT`), par ex. `128MiB`, `1GiB` ou octets. Le runtime collecte plus souvent à l'approche, il ne refuse jamais de mémoire |
| `SP_RUNTIME_AUTO_MEMORY_LIMIT` | `true` | Lorsqu'aucun plafond n'est défini : en dériver un depuis la limite mémoire cgroup du conteneur × le ratio ci-dessous. Sans limite cgroup, un hôte Linux avec au plus 2 Go de RAM en reçoit la moitié |
| `SP_RUNTIME_MEMORY_LIMIT_RATIO` | `0.9` | Fraction de la limite cgroup utilisée comme plafond souple |
| `SP_RUNTIME_GC_PERCENT` | - | Cible de croissance du heap (`GOGC`). Plus bas réduit la mémoire au prix de plus de travail GC. Vide laisse la valeur par défaut de Go (100) |

La ligne de log au démarrage `Runtime memory guardrails applied` montre les valeurs
effectives et leur provenance. Pour les petits hôtes voir
[Petits hôtes](/installation/linux#small-hosts-1-gb-and-less).

### Contrôles écrits par IA {#ai-authored-checks}

| Variable | Valeur par défaut | Description |
|----------|---------|-------------|
| `SP_AI_PROVIDER` | - | `openai` (Chat Completions, et aussi tout endpoint compatible OpenAI) ou `anthropic` (API Messages). Vide désactive la fonctionnalité |
| `SP_AI_BASE_URL` | défaut du driver | URL de base de l'endpoint, par ex. `https://ark.ap-southeast.bytepluses.com/api/v3` pour BytePlus ModelArk |
| `SP_AI_API_KEY` | - | Clé du fournisseur. Jamais journalisée, jamais envoyée aux workers ni aux agents |
| `SP_AI_MODEL` | - | Identifiant du modèle, passé tel quel. Requis lorsque `SP_AI_PROVIDER` est défini |
| `SP_AI_MAX_TURNS` | `12` | Plafond de la boucle d'agent (appels LLM par génération ou réparation) |
| `SP_AI_TIMEOUT` | `120s` | Délai d'un appel LLM |

Voir [Contrôles écrits par IA](/features/ai-authored-checks).

### Développement {#development}

| Variable | Description |
|----------|-------------|
| `SP_REDIRECTS` | Redirections du proxy de dev (format : `/path:host:port/target,...`) |

## Exemple de configuration {#example-configuration}

### Variables d'environnement {#environment-variables}

```bash
# Database (PostgreSQL)
SP_DB_TYPE=postgres
SP_DB_URL=postgresql://solidping:password@localhost:5432/solidping?sslmode=disable

# Server
SP_BASE_URL=https://monitoring.example.com
SP_SERVER_LISTEN=:4000

# Workers
SP_SERVER_JOB_WORKER_NB=4
SP_SERVER_CHECK_WORKER_NB=8

# Authentication (leave SP_AUTH_JWT_SECRET unset to auto-generate a secret)
SP_AUTH_JWT_SECRET=$(openssl rand -base64 48)
SP_GOOGLE_CLIENT_ID=your-google-client-id
SP_GOOGLE_CLIENT_SECRET=your-google-client-secret

# Logging
SP_LOG_LEVEL=info
SP_LOG_FORMAT=auto
```

### Fichier de configuration (config.yml) {#configuration-file-configyml}

```yaml
db:
  type: postgres
  url: postgresql://solidping:password@localhost:5432/solidping?sslmode=disable

base_url: https://monitoring.example.com

server:
  listen: ":4000"
  job_worker:
    nb: 4
  check_worker:
    nb: 8
  shutdown_timeout: 30s

auth:
  # Leave jwt_secret unset to auto-generate a secret, or set it to the output
  # of `openssl rand -base64 48` (at least 32 bytes).
  # jwt_secret: <output of openssl rand -base64 48>

email:
  enabled: true
  host: smtp.example.com
  port: 587
  username: noreply@example.com
  password: smtp-password
  from: noreply@example.com
  from_name: SolidPing

slack:
  app_id: your-slack-app-id
  client_id: your-slack-client-id
  client_secret: your-slack-client-secret
  signing_secret: your-slack-signing-secret
```

## Configuration CLI {#cli-configuration}

Le client CLI de SolidPing (`sp`) utilise sa propre configuration :

| Variable | Valeur par défaut | Description |
|----------|---------|-------------|
| `SOLIDPING_CONFIG` | `~/.config/solidping/settings.json` | Chemin du fichier de config CLI |
| `SOLIDPING_URL` | - | Surcharge de l'URL du serveur |
| `SOLIDPING_ORG` | - | Surcharge de l'organisation |
| `SOLIDPING_VERBOSE` | `false` | Logs CLI verbeux |

## Sections {#sections}

- [Configuration de la base de données](/configuration/database) - Options PostgreSQL et SQLite
- [Notifications](/configuration/notifications) - E-mail, Slack, Discord, webhooks, et plus
- [Authentification](/configuration/authentication) - Fournisseurs OAuth, 2FA, et contrôle d'accès
- [Sécurité et chiffrement](/configuration/security) - Chiffrement des identifiants au repos, et jetons stockés hachés pour qu'un dump de base de données ne rejoue rien
- [En-têtes de sécurité](/configuration/security-headers) - Content-Security-Policy, framing et intégration des pages de statut
- [Stockage de fichiers](/configuration/file-storage) - Où sont stockés les blobs téléversés (logos d'org, assets de pages de statut, captures d'écran), et le piège du volume en conteneur
- [Archive des résultats](/configuration/result-archive) - Conserver optionnellement les résultats supprimés par l'agrégation, sous forme de fichiers Vortex dans le stockage de fichiers
- [Analytique produit](/configuration/analytics) - Intégration PostHog optionnelle, désactivée tant qu'elle n'est pas configurée
- [Rétention des données](/configuration/data-retention) - Combien de temps sont conservés les résultats bruts et les résumés, et comment l'ajuster

## Recommandations de sécurité {#security-recommendations}

:::warning Sécurité en production
Changez toujours ceci en production :
- Ne copiez jamais un exemple de `SP_AUTH_JWT_SECRET` de ces docs : laissez-le vide pour que SolidPing en génère un, ou définissez une valeur aléatoire d'au moins 32 octets (voir [Configuration JWT](/configuration/authentication#jwt-configuration))
- Mots de passe de la base de données - Utilisez des mots de passe forts et uniques
- Définissez `SP_BASE_URL` à votre URL publique
- Identifiants e-mail - Stockez-les de façon sécurisée, ne les commitez jamais dans un gestionnaire de versions
:::
