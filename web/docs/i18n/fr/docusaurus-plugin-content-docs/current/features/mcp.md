---
sidebar_position: 7
title: Serveur MCP (accès IA)
---

# Serveur MCP

SolidPing embarque un serveur **Model Context Protocol (MCP)** intégré, permettant aux assistants IA et aux agents LLM de lire et gérer vos données de surveillance via une interface d'outils standard. Pointez un client capable de MCP (comme Claude) vers SolidPing et il peut lister les contrôles, inspecter les incidents, construire des pages de statut et planifier des fenêtres de maintenance — tout cela cantonné à une seule organisation.

Si votre tableau de bord tourne, le chemin le plus rapide est la page **AI assistants** — `/d/orgs/<org>/mcp`, liée depuis la barre latérale principale (ouvrir l'URL de l'endpoint MCP dans un navigateur y mène aussi). Elle contient des snippets copiables et des boutons d'installation en un clic pré-remplis avec l'URL de votre instance. Cette page couvre la même matière pour référence, plus les détails du protocole sous-jacent.

## Se connecter avec juste l'URL {#connect-with-just-the-url}

Le serveur MCP de SolidPing prend en charge le flux complet d'autorisation **OAuth 2.1**, y compris la découverte de métadonnées ([RFC 9728](https://datatracker.ietf.org/doc/html/rfc9728), [RFC 8414](https://datatracker.ietf.org/doc/html/rfc8414)) et l'enregistrement dynamique de client. En pratique, cela signifie qu'un client MCP capable d'OAuth n'a besoin que **de l'URL du serveur** — pas de jeton manuel, pas de fichier de config à éditer à la main :

| Propriété | Valeur |
|----------|-------|
| URL | `{SP_BASE_URL}/api/v1/mcp` |
| Transport | JSON-RPC 2.0 sur HTTP (Streamable HTTP) |
| Version du protocole | `2025-06-18` (retombe à `2025-03-26` sur demande) |

Collez cette URL dans votre client, connectez-vous quand il vous y invite, et approuvez le scope demandé — c'est toute la configuration.

### Claude (claude.ai / desktop) {#claude-claudeai--desktop}

Claude n'a pas encore de lien d'installation en un clic public pour les connecteurs personnalisés, donc ajoutez-le manuellement :

1. Settings → Connectors → Add custom connector
2. Collez l'URL ci-dessus
3. Connectez-vous et approuvez le scope demandé

### Claude Code {#claude-code}

```bash
claude mcp add --transport http solidping {SP_BASE_URL}/api/v1/mcp
```

### Cursor {#cursor}

Cursor prend en charge un lien profond d'installation en un clic :

```
cursor://anysphere.cursor-deeplink/mcp/install?name=solidping&config=<base64 of {"url": "{SP_BASE_URL}/api/v1/mcp"}>
```

La page AI assistants du tableau de bord le rend comme un bouton prêt à cliquer avec l'URL de votre instance déjà encodée.

### VS Code {#vs-code}

VS Code prend en charge un lien profond d'installation en un clic similaire (une variante `-insiders` existe pour VS Code Insiders) :

```
vscode:mcp/install?<url-encoded {"name": "solidping", "type": "http", "url": "{SP_BASE_URL}/api/v1/mcp"}>
```

Là encore, la page AI assistants du tableau de bord vous donne un bouton pré-rempli pour les deux.

### Tout autre client MCP {#any-other-mcp-client}

La plupart des autres clients acceptent un bloc JSON `mcpServers` avec juste une URL — pas d'en-têtes, pas de jeton :

```json
{
  "mcpServers": {
    "solidping": {
      "url": "https://monitoring.example.com/api/v1/mcp"
    }
  }
}
```

Remplacez l'URL par votre `SP_BASE_URL`. Le client découvre lui-même les endpoints OAuth (voir ci-dessous) et vous guide dans la connexion.

## Fonctionnement du flux URL seule {#how-the-url-only-flow-works}

Un client conscient du MCP distant résout tout ce dont il a besoin depuis la seule URL du serveur, via ces endpoints de découverte :

| Endpoint | Objectif |
|----------|---------|
| `/.well-known/oauth-protected-resource` | RFC 9728 — dit au client quel serveur d'autorisation protège cette ressource |
| `/.well-known/oauth-authorization-server` | RFC 8414 — les métadonnées du serveur d'autorisation (endpoints, flux pris en charge) |
| `/.well-known/openid-configuration` | Alias du précédent, pour les clients qui ne sondent que le chemin façon OIDC |
| `/api/v1/oauth/register` | Enregistrement dynamique de client ([RFC 7591](https://datatracker.ietf.org/doc/html/rfc7591)) — le client s'enregistre lui-même, aucun client ID pré-partagé requis |

Le client exécute ensuite un flux standard OAuth 2.1 de code d'autorisation avec PKCE, aboutissant sur l'écran de consentement du tableau de bord, où vous approuvez le scope demandé (`mcp` ou `mcp:read` — voir ci-dessous).

### Clients confidentiels (client_secret) {#confidential-clients-client_secret}

Chaque client MCP natif et basé navigateur ci-dessus s'enregistre comme client **public** (`token_endpoint_auth_method: none`) — PKCE est sa seule authentification, et rien de ce qui suit ne l'affecte.

Un client qui s'enregistre avec `token_endpoint_auth_method` défini à `client_secret_post` ou `client_secret_basic` est **confidentiel** : l'enregistrement renvoie un `client_secret` une fois, et chaque appel ultérieur au token endpoint doit le présenter, soit comme champ `client_secret` du corps, soit comme en-tête HTTP Basic (`client_id` comme nom d'utilisateur, secret comme mot de passe). Un client confidentiel avec un secret manquant ou erroné reçoit un `401 invalid_client` — la même réponse qu'un `client_id` non enregistré, si bien que le token endpoint ne peut pas servir à énumérer les clients enregistrés.

:::warning Changement cassant
Les versions antérieures créaient et stockaient un secret pour les clients confidentiels mais ne le vérifiaient jamais au token endpoint. Si vous avez enregistré un client confidentiel avant ce changement, il doit maintenant réellement envoyer son secret. Un opérateur qui a besoin d'une courte fenêtre de migration peut définir le paramètre système `oauth.enforce_client_secret` à `false` : un mauvais secret est alors seulement journalisé (une fois par client, en WARN) et le jeton est quand même émis. Remettez-le à `true` (le défaut) une fois que chaque client confidentiel a été mis à jour.
:::

## Authentification et scopes {#authentication--scopes}

Chaque appel exige un jeton, avec une exception délibérée : le **handshake** MCP
(`initialize` et `notifications/initialized`) est répondu sans, afin que les
annuaires MCP et l'autodécouverte des clients puissent introspecter le serveur avant toute connexion.
Le handshake ne renvoie que des faits publics — la version du protocole, les trois
drapeaux de capacités, et le nom et la version du serveur — et ne crée aucune session.
Tout le reste, `tools/list` et `resources/list` inclus, répond
`401 NO_TOKEN` sans jeton.

Certains clients ne démarrent la connexion OAuth que lorsque le handshake lui-même est refusé.
Pour ceux-là, ajoutez `auth=required` à l'URL de l'endpoint et `initialize` reçoit
aussi le défi 401 :

```
https://monitoring.example.com/api/v1/mcp?auth=required
```

Quel que soit le chemin par lequel arrive un jeton — consentement OAuth ou PAT manuel (ci-dessous) — il doit porter l'un des :

| Scope | Accès |
|-------|--------|
| `mcp` | Accès complet — lire et muter |
| `mcp:read` | Lecture seule — outils de listing/get uniquement ; les outils de mutation sont refusés |
| `knowledge:write` | Avec `mcp:read` seulement : permet aussi à `write_knowledge` d'écrire. Donné aux [tokens d'agent IA](/features/ai-agent-a2a#give-the-agent-a-solidping-mcp-token) |

Un jeton sans l'un de ces scopes est rejeté avec un `403`. Les jetons en lecture seule (`mcp:read`) peuvent utiliser chaque outil de listing et d'inspection ; les outils qui changent l'état exigent le scope complet `mcp`. L'écran de consentement OAuth montre lequel un client qui se connecte demande, et rend une variante distincte en lecture seule lorsque c'est `mcp:read`.

### Votre rôle limite aussi les mutations {#your-role-gates-mutations-too}

Le scope n'est que la moitié du verrou. Un outil de mutation exige aussi **au moins le rôle `user`** dans l'organisation que vous appelez — le même plancher en lecture seule que l'API REST applique. Voir [Rôles des membres](/configuration/authentication#member-roles). Un membre avec le rôle `viewer` peut tout lire et ne rien changer, si bien que ses jetons listent et inspectent bien mais sont refusés sur chaque outil create/update/delete/set, **même avec le scope complet `mcp`** :

```json
{
  "jsonrpc": "2.0",
  "id": 1,
  "error": {
    "code": -32002,
    "message": "Tool create_check requires the user role in this organization"
  }
}
```

Deux conséquences à connaître :

- **Accorder le scope `mcp` n'accorde pas l'accès en écriture.** Si votre client rapporte cette erreur alors que l'écran de consentement demandait clairement le `mcp` complet, le jeton est bon — c'est votre rôle qui est la limite. Demandez à un admin de l'org de l'élever à `user`.
- **Le rôle est lu depuis votre appartenance, pas depuis le jeton.** Rétrograder quelqu'un à `viewer` désarme ses jetons MCP existants dès le prochain appel d'outil ; il n'y a rien à révoquer ni à ré-émettre.

`create_integration` exige le rôle `admin`, comme créer une intégration dans le tableau de bord : un jeton `user` reçoit `Tool create_integration requires the admin role in this organization`.

Ainsi un refus sur un outil de mutation signifie l'une de deux choses : le jeton ne porte que `mcp:read` (corrigez le jeton), ou la personne derrière est un `viewer` (corrigez le rôle). Le message dit laquelle.

## Capacités {#capabilities}

Les outils sont groupés en **toolsets**. `tools/list` renvoie `core` et
`statuspages` (23 outils) sauf si vous en demandez plus.

| Toolset | Listé par défaut | Outils |
|---|---|---|
| `core` | oui | `list_checks`, `get_check`, `create_check`, `update_check`, `delete_check`, `validate_check`, `run_check`, `diagnose_check`, `list_results`, `list_incidents`, `get_incident`, `list_check_types`, `list_regions`, `list_check_groups`, `probe` |
| `statuspages` | oui | `list_status_pages`, `get_status_page`, `create_status_page`, `update_status_page`, `delete_status_page`, `manage_status_page_section`, `manage_status_page_resource`, `manage_status_page_incident` |
| `admin` | non | `list_integrations`, `create_integration`, `list_maintenance_windows`, `get_maintenance_window`, `create_maintenance_window`, `update_maintenance_window`, `delete_maintenance_window`, `set_maintenance_window_checks` |
| `legacy` | non | les 19 noms dépréciés listés ci-dessous |

Choisissez les toolsets avec le paramètre `toolsets` sur l'URL de l'endpoint :

```
https://monitoring.example.com/api/v1/mcp?toolsets=all
```

- `core`, `statuspages`, `admin` et `legacy` peuvent être combinés avec des virgules.
- `all` signifie `core,statuspages,admin`. `all,legacy` liste toute l'ancienne surface.
- Un nom inconnu est refusé avec une erreur JSON-RPC invalid-params qui nomme les valides.
- `solidping mcp --stdio` prend la même liste depuis `--toolsets` ou `SP_MCP_TOOLSETS`.

La sélection ne change que ce qui est **listé**. Chaque outil, listé ou non, peut être
appelé par son nom, et passe par les mêmes vérifications de scope et de rôle.

Ce que couvrent les outils :

- **Contrôles** : lister, obtenir, créer, mettre à jour, supprimer, valider une config, exécuter maintenant, diagnostiquer.
- **Résultats et incidents** : lister les résultats, lister et obtenir les incidents.
  `get_incident` avec `include: ["notifications"]` ajoute les tentatives de notification.
- **Types de contrôles** : `list_check_types` liste les types ; avec `type` il renvoie
  des configs d'exemple prêtes à l'emploi pour ce type.
- **Écriture de contrôles js** : `probe` exécute un script (`kind: "script"`), récupère une
  page (`kind: "fetch"`) ou en fait un instantané dans le navigateur du serveur (`kind: "browser"`), pour que
  votre propre agent puisse écrire un [contrôle js](/features/javascript-checks) sans que
  SolidPing n'appelle un LLM ([contrôles écrits par IA](/features/ai-authored-checks)).
  Il n'écrit rien dans SolidPing, mais `kind: "script"` et `kind: "browser"` exécutent
  du code ou un navigateur sur le serveur, si bien qu'ils exigent le scope complet `mcp` et le
  rôle `user`, comme l'exécution de test du tableau de bord ; `kind: "fetch"` fonctionne avec
  des jetons `mcp:read`. Une organisation exécute un probe à la fois et au plus 20 à la
  minute ; un probe envoyé pendant qu'un autre tourne reçoit « too many runs in
  progress, retry in 5 s ».
- **Pages de statut** : les pages ont leurs propres outils CRUD. `get_status_page` avec
  `include: ["sections", "resources", "incidents"]` lit les sous-ressources, et
  `manage_status_page_section`, `manage_status_page_resource` et
  `manage_status_page_incident` les modifient avec un argument `action`.
- **Fenêtres de maintenance et intégrations** (toolset `admin`).
- **Connaissance** : `get_ops_context` renvoie ce que voit l'agent pour un contrôle ou un incident,
  `list_knowledge` et `get_knowledge` lisent les [contextes, notes et runbooks](/features/knowledge),
  `write_knowledge` les écrit.

Les outils `manage_status_page_*` portent plusieurs actions, dont une supprime, si
bien qu'ils sont annotés `destructiveHint: true` et `idempotentHint: false`. Votre
client peut demander une confirmation même sur une création. Chaque action exige le scope `mcp`.

### Noms d'outils dépréciés {#deprecated-tool-names}

Ces noms fonctionnent toujours avec les mêmes arguments et résultats. Ils ne sont listés
qu'avec `toolsets=legacy` et seront retirés dans une version ultérieure.

| Déprécié | Utiliser |
|---|---|
| `run_js_script`, `fetch_page`, `browser_snapshot` | `probe` avec `kind` `script`, `fetch`, `browser` |
| `get_check_type_samples` | `list_check_types` avec `type` |
| `incident_notifications_list` | `get_incident` avec `include: ["notifications"]` |
| `list_status_page_sections`, `list_status_page_resources`, `list_status_page_incidents` | `get_status_page` avec `include` |
| `create_` / `update_` / `delete_status_page_section` | `manage_status_page_section` avec `action` |
| `create_` / `update_` / `delete_status_page_resource` | `manage_status_page_resource` avec `action` |
| `create_status_page_incident`, `update_status_page_incident`, `create_status_page_incident_update`, `create_incident_publication`, `delete_incident_publication` | `manage_status_page_incident` avec `action` `create`, `update`, `add_update`, `publish`, `unpublish` |

Chaque outil déclare aussi les **annotations d'outil** MCP (`readOnlyHint`,
`destructiveHint`, `idempotentHint`, `openWorldHint`) et un
**schéma de sortie**, pour qu'un client puisse distinguer les lectures des écritures et sache
ce qu'un outil renvoie avant de l'appeler. Les résultats de listing reviennent en
`{data: [...]}` (avec un bloc `pagination` lorsque l'outil pagine),
à l'image de l'API REST.

## Agents headless / CI {#headless-agents--ci}

Le flux OAuth ci-dessus exige une connexion interactive — bien pour une personne connectant son propre client, pas pour une tâche CI ou un agent non supervisé. Pour ceux-là, créez plutôt un **jeton d'accès personnel (PAT)** et passez-le comme jeton bearer :

Créez un jeton d'API depuis le tableau de bord ou avec le [CLI](/cli) (`sp tokens create`), puis configurez votre client avec un en-tête `Authorization` :

```json
{
  "mcpServers": {
    "solidping": {
      "url": "https://monitoring.example.com/api/v1/mcp",
      "headers": {
        "Authorization": "Bearer <your-token>"
      }
    }
  }
}
```

Remplacez l'URL par votre `SP_BASE_URL` et fournissez un jeton portant le scope `mcp` ou `mcp:read`. L'API elle-même accepte un champ `scopes` à la création de jeton (`mcp:read` pour la lecture seule) ; la page des jetons du tableau de bord n'expose pas encore de sélecteur de scope dans son UI, si bien qu'un jeton scopé doit actuellement être créé via l'API ou le CLI.

Les jetons d'accès OAuth et les jetons scopés (tout jeton créé avec `scopes`) ne fonctionnent que sur `/api/v1/mcp`. Le reste de l'API REST, le socket live-events et l'écran de consentement OAuth leur répondent `401 INVALID_TOKEN` (« This token is only valid for the MCP endpoint »), si bien qu'un grant `mcp:read` ne peut jamais agir avec votre rôle complet. Pour scripter l'API REST, utilisez un jeton créé sans `scopes`.

## Clients qui exécutent une commande (stdio) {#clients-that-run-a-command-stdio}

Certains clients MCP ne font que lancer une commande et lui parler via stdin/stdout. Le [CLI](/cli) les couvre : `sp mcp` relaie chaque message vers l'endpoint `/api/v1/mcp` de votre instance avec vos identifiants et réécrit les réponses.

```json
{
  "mcpServers": {
    "solidping": {
      "command": "sp",
      "args": ["mcp"],
      "env": {
        "SOLIDPING_URL": "https://monitoring.example.com",
        "SP_TOKEN": "<your-token>"
      }
    }
  }
}
```

`SP_TOKEN` est un jeton d'accès personnel (voir ci-dessus). Omettez-le pour utiliser la connexion enregistrée par `sp auth login`, que `sp mcp` rafraîchit de lui-même lorsqu'elle expire. Le serveur applique les mêmes scopes et rôles qu'en HTTP. Les logs vont sur stderr, si bien qu'ils ne se mélangent jamais au protocole.

### Sans serveur en marche (`solidping mcp --stdio`) {#without-a-running-server-solidping-mcp---stdio}

Le binaire du serveur peut aussi être le serveur MCP lui-même, sur sa propre base de données, sans listener HTTP ni jeton. C'est ce que les annuaires MCP qui exécutent une commande dans un conteneur (Glama, `mcp-proxy`) exigent :

```json
["solidping", "mcp", "--stdio"]
```

Il démarre tout ce que `solidping serve` démarre sauf le listener HTTP : base de données, migrations, tâches d'arrière-plan et workers de contrôles. Les contrôles que vous créez via MCP s'exécutent et produisent des résultats. Il lit la même configuration que `serve` (`SP_DB_TYPE`, `SP_DB_DIR`, `SP_DB_URL`, ...). Stdout ne porte que du JSON-RPC, les logs vont sur stderr, et la commande se termine quand stdin se ferme.

**Au nom de qui la session agit-elle.** Il n'y a pas de jeton : quiconque peut exécuter la commande détient déjà les identifiants de la base de données. La session agit comme le **propriétaire de l'organisation par défaut**. Deux drapeaux changent cela :

- `--org <slug>` choisit une autre organisation (son propriétaire, la plus ancienne s'il y en a plusieurs).
- `--user <e-mail ou uid>` agit comme ce membre au lieu du propriétaire.

Une organisation ou un utilisateur inconnu, un utilisateur qui n'est pas membre de l'organisation, ou une organisation sans propriétaire arrêtent la commande avec une erreur sur stderr et un code de sortie non nul. Le rôle du membre s'applique quand même : un `viewer` peut lire mais pas écrire. Sur une base de données neuve, la session agit comme le `admin@solidping.io` seedé, et le changement de mot de passe en attente ne la bloque pas.

Avec l'image Docker publiée, remplacez l'entrypoint (l'image exécute `solidping serve`) et sautez son healthcheck HTTP :

```json
{
  "mcpServers": {
    "solidping": {
      "command": "docker",
      "args": ["run", "-i", "--rm", "--no-healthcheck",
               "--entrypoint", "/app/solidping", "-v", "solidping-data:/data",
               "ghcr.io/fclairamb/solidping", "mcp", "--stdio", "--org", "default"]
    }
  }
}
```

## Voir aussi {#see-also}

La page **AI assistants** dans la barre latérale du tableau de bord (`/d/orgs/<org>/mcp`) contient les mêmes instructions rendues avec l'URL réelle de votre instance — boutons de copie et liens d'installation en un clic inclus.
