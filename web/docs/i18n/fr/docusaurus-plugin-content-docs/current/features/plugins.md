---
sidebar_position: 28
title: Plugins de contrôle
---

# Plugins de contrôle

Un plugin de contrôle ajoute un type de contrôle sans modifier SolidPing lui-même :
un protocole confidentiel, une sonde maison, un script Nagios `check_*` existant. Le
plugin embarque son propre schéma de configuration et son propre code. SolidPing
valide les configurations contre le schéma, les stocke comme n'importe quel autre
contrôle, chiffre les champs que le schéma marque comme secrets, et exécute le
plugin sur les workers qui l'ont chargé.

Les plugins sont chargés depuis un répertoire défini par l'opérateur :

```bash
SP_PLUGINS_DIR=/etc/solidping/plugins solidping serve
```

`SP_PLUGINS_DIR` (clé de configuration `plugins.dir`) est non défini par défaut, ce
qui désactive les plugins. Un agent de localisation privée lit son propre
`SP_PLUGINS_DIR`, donc un agent peut exécuter des plugins que les workers cloud
n'ont pas.

Quand un agent se connecte, il envoie le manifeste et le schéma de chaque type de
plugin qu'il a chargé. Le serveur les conserve pour l'organisation de l'agent
seulement, pour que le formulaire de contrôle et la validation de ces types
continuent de fonctionner pendant que l'agent est hors ligne. Une autre
organisation ne les voit jamais. Les types de plugins d'un agent de plateforme
(system) ne sont pas conservés : installez aussi ces plugins sur le serveur. Un
rapport contient au plus 32 types et 64 KiB de schéma par type.

Un plugin est le moyen le plus simple d'exécuter votre propre sonde. Pour remplacer
l'agent lui-même par un worker à vous, voir le
[protocole WebSocket d'agent](/internal/agent-websocket-protocol).

## Le dossier du plugin {#the-plugin-folder}

Un dossier par plugin, chacun avec un `manifest.json` :

```text
plugins/
  gopher/
    manifest.json
    schema.json
    check.js
```

```json
{
  "name": "gopher",
  "version": "1.0.0",
  "protocol": "js",
  "entry": "check.js",
  "types": [{
    "type": "x-gopher",
    "description": "Check a Gopher server (RFC 1436)",
    "labels": ["safe", "category:network"],
    "schema": "schema.json",
    "minPeriod": "1m",
    "defaultPeriod": "5m"
  }]
}
```

| Champ | Signification |
|---|---|
| `name`, `version` | Affichés avec le type dans l'API (`plugin: {name, version}`) |
| `protocol` | `js`, `exec` ou `nagios`, voir plus bas |
| `entry` | Le script ou l'exécutable, relatif au dossier du plugin. Il ne peut pas pointer en dehors du dossier, et une configuration de contrôle ne peut jamais nommer une commande |
| `args` | `nagios` uniquement : le gabarit d'arguments, voir plus bas |
| `types[].type` | Le type de contrôle. Il doit commencer par `x-` et utiliser `a-z`, `0-9` et `-`, pour ne jamais entrer en collision avec un type intégré |
| `types[].schema` | JSON Schema (draft 2020-12) du `config` du contrôle, relatif au dossier du plugin |
| `types[].labels` | `safe` ou `unsafe`, plus un libellé `category:*` pour le sélecteur de type |
| `types[].minPeriod`, `defaultPeriod`, `maxPeriod` | Durées Go (`30s`, `5m`) |
| `types[].validate` | `exec` uniquement : demander aussi au plugin de valider une configuration que le schéma a acceptée |

Un plugin qui échoue à charger est journalisé puis ignoré. Il n'arrête jamais le
serveur ni les autres plugins. Les causes : un manifeste manquant ou invalide, un
type sans le préfixe `x-`, un type déclaré deux fois, un schéma qui ne compile pas,
un fichier d'entrée manquant, ou une entrée en dehors du dossier du plugin.

Les types de plugins ne sont pas comptés dans le nombre de types de contrôles que
SolidPing annonce.

## Le schéma est le validateur {#the-schema-is-the-validator}

Pour un type intégré, le JSON Schema publié ne fait que décrire la configuration.
Pour un type de plugin, le schéma du manifeste **est** le validateur : une
configuration qu'il rejette est refusée à la création et à la mise à jour avec
`VALIDATION_ERROR`, en nommant la clé. Le plugin lui-même n'est pas contacté.

Les clés listées dans `x-solidping-secret-fields` sont stockées chiffrées et omises
des exports, exactement comme un champ de mot de passe intégré :

```json
{
  "type": "object",
  "properties": {
    "host": {"type": "string"},
    "token": {"type": "string"}
  },
  "required": ["host"],
  "x-solidping-secret-fields": ["token"]
}
```

Le schéma est servi à `GET /api/v1/checks/schema/x-gopher`, avec une clé
`x-solidping-plugin` nommant le plugin.
`GET /api/v1/orgs/{org}/check-types/x-gopher/schema` sert le même document,
plus les types que les agents de l'organisation ont rapportés. Le tableau de bord
n'a pas de formulaire pour un type de plugin : il édite la configuration en JSON et
la vérifie contre ce schéma pendant la saisie.

## Plugins JavaScript (`protocol: js`) {#javascript-plugins-protocol-js}

Le script d'entrée s'exécute dans le même runtime isolé qu'un
[contrôle JavaScript](/features/javascript-checks) : `http`, `tcp`, `udp`,
`websocket`, `solidping.check()`, la politique de sortie, les tunnels SSH et
l'échéance s'appliquent tous, et il s'exécute sur les workers cloud et les agents
sans rien à installer. Le script est plafonné à 64 KiB et doit compiler au
chargement.

La configuration validée est la globale `config` en lecture seule, champs secrets
compris. Le script renvoie le même objet qu'un contrôle `js` :

```js
var conn = tcp.connect(config.host + ":" + (config.port || 70));
if (!conn.ok) {
  return { status: "down", output: { message: "connect failed", error: conn.error } };
}
// ...
return { status: "up", output: { message: firstLine }, metrics: { bytes: n } };
```

`status` vaut `up`, `down`, `timeout`, `error` ou `warning`.

## Plugins exécutables (`protocol: exec`) {#executable-plugins-protocol-exec}

Un processus de longue durée par plugin, démarré à la première utilisation,
dialoguant en JSON-RPC 2.0 sur stdin et stdout, un message par ligne. stderr va dans
le log du serveur. Un processus planté est redémarré à l'appel suivant, avec un
backoff ; les requêtes en vol au moment de sa mort se terminent en `error`.

```json
{"jsonrpc":"2.0","id":1,"method":"execute","params":{"type":"x-acme","config":{"host":"acme.com"},"deadline":"2026-10-17T12:00:05Z"}}
{"jsonrpc":"2.0","id":1,"result":{"status":"up","output":{"message":"ok"},"metrics":{"latency_ms":12}}}
```

Avec `"validate": true` sur un type, le serveur envoie aussi `validate`
(`{type, config}`) après que le schéma a accepté une configuration, et attend
`{"errors": [{"field": "host", "message": "is not allowed"}]}` (vide si valide).

Le processus reçoit un environnement minimal (`PATH`, `HOME`, `LANG`, `TZ`,
`SOLIDPING_PLUGIN_DIR`), jamais celui du serveur lui-même.

## Plugins Nagios (`protocol: nagios`) {#nagios-plugins-protocol-nagios}

Le plugin est exécuté une fois par contrôle, avec des arguments construits depuis la
configuration via le gabarit `args` du manifeste. `{{key}}` est remplacé par la
valeur de configuration de cette clé, chaque argument reste un argument (pas de
shell), et un argument qui finit vide est abandonné :

```json
{
  "name": "nagios-http",
  "version": "1.0.0",
  "protocol": "nagios",
  "entry": "check_http",
  "args": ["-H", "{{host}}", "-p", "{{port}}"],
  "types": [{"type": "x-nagios-http", "description": "check_http", "schema": "schema.json"}]
}
```

| Code de sortie | Statut |
|---|---|
| 0 | `up` |
| 1 | `warning` |
| 2 | `down` |
| 3 ou autre chose | `error` |

La première ligne de stdout devient `output.message`. Les perfdata après `|`
(`label=value[UOM];warn;crit;min;max`) deviennent des métriques ; un élément
malformé est ignoré. Quand le contrôle expire, tout le groupe de processus est tué.

## Plugins HTTP (`protocol: http`) {#http-plugins-protocol-http}

Le plugin est un service que l'opérateur fait tourner, joint en HTTP. Il convient à
un runtime lourd (JVM, Python avec bibliothèques natives), à un pool de connexions
maintenu ouvert entre les exécutions, ou à un service de sonde qu'une équipe exploite
déjà. Le manifeste ne contient ni types ni version : ils viennent du service.

```json
{
  "name": "finger",
  "protocol": "http",
  "url": "http://127.0.0.1:7979",
  "secretEnv": "SP_PLUGIN_FINGER_KEYS"
}
```

`secretEnv` nomme la variable d'environnement contenant l'ensemble de clés de
signature, la clé la plus récente en premier :

```bash
SP_PLUGIN_FINGER_KEYS='[{"id":"2026-10","secret":"<random>"}]'
```

Le plugin est ignoré (journalisé, le démarrage continue) quand l'URL n'est pas en
`http` ou `https`, quand elle est en `http://` vers un hôte autre que loopback (les
requêtes transportent des secrets déchiffrés), ou quand la variable est non définie,
vide ou n'est pas un ensemble de clés valide. Une URL en `https://` vers un autre
hôte se charge avec un avertissement.

### Endpoints {#endpoints}

Les corps sont les messages du protocole exec, sans l'enveloppe JSON-RPC.

`GET /checkers` liste les types. Le nœud l'appelle au chargement, puis toutes les
60 s :

```json
{
  "protocolVersion": 1,
  "version": "1.2.0",
  "data": [{
    "type": "x-finger",
    "description": "Check a Finger server (RFC 1288)",
    "labels": ["category:network"],
    "schema": {"type": "object", "properties": {"host": {"type": "string"}}, "required": ["host"]},
    "minPeriod": "1m",
    "defaultPeriod": "5m",
    "validate": true
  }]
}
```

- Chaque type est vérifié comme un type de manifeste (préfixe `x-`, unique entre
  plugins, schéma qui compile). Un type invalide est ignoré, les autres se chargent.
  Un `protocolVersion` inconnu refuse tout le plugin.
- Un type qui disparaît de la liste est désenregistré sur ce nœud. Ses contrôles
  sont conservés et attendent un worker qui l'a.
- Quand l'appel échoue, le nœud garde la dernière bonne liste. Après 3 échecs de
  suite, il cesse d'annoncer les types, pour que les tâches aillent vers des nœuds
  dont le service est actif. Le prochain succès les annonce à nouveau.
- Un agent envoie la liste au serveur comme tout manifeste de plugin, à nouveau
  quand elle change.

`POST /execute` exécute un contrôle :

```json
{"type": "x-finger", "config": {"host": "finger.acme.com", "port": 79}, "deadline": "2026-10-17T12:00:05Z"}
```

```json
{"status": "up", "metrics": {"bytes": 312, "lines": 6}, "output": {"message": "Login: alice"}}
```

`POST /validate` n'est appelé que pour un type avec `"validate": true`, après que le
schéma a accepté la configuration, sur un nœud qui héberge le plugin :

```json
{"type": "x-finger", "config": {"host": "finger.acme.com", "user": "alice"}}
```

```json
{"errors": [{"field": "user", "message": "must be a single line"}]}
```

Une liste vide signifie valide. Les erreurs sont répondues comme
`VALIDATION_ERROR`. Un service qui est en panne, répond autre chose que 200 ou met
plus de 2 s est journalisé, et l'enregistrement passe sur le seul schéma.

### Correspondance des échecs {#failure-mapping}

| Ce qui s'est passé | Statut |
|---|---|
| 200 avec un corps valide | le statut du plugin, sous réserve des plafonds de résultat |
| Pas de réponse avant l'échéance du contrôle | `timeout` |
| Connexion refusée, non-200, une redirection, un corps de plus de 1 MiB, JSON invalide, statut inconnu | `error`, `output.message` nomme l'échec |

Un plugin cassé n'est jamais `down` : ce statut est réservé à la cible. Les
redirections ne sont pas suivies, car elles pourraient envoyer les secrets
ailleurs. Le client vérifie TLS, ignore les variables de proxy, et ne passe pas par
le garde-fou de sortie : l'URL est une configuration d'opérateur.

### Vérifier la signature {#verifying-the-signature}

Chaque requête porte trois en-têtes :

| En-tête | Valeur |
|---|---|
| `X-SP-Timestamp` | Secondes Unix |
| `X-SP-Key-Id` | id de la clé qui a signé |
| `X-SP-Signature` | `v1,` puis base64 HMAC-SHA256 |

La chaîne signée est
`<timestamp>.<METHOD>.<path>.<hex sha256 du corps>`, où `path` est le chemin de la
requête (avec le propre préfixe de l'URL, le cas échéant) et le corps est vide pour
`GET /checkers`. Pour vérifier, dans n'importe quel langage : trouvez la clé par son
id, reconstruisez la chaîne, calculez le HMAC avec le secret de cette clé, comparez
en temps constant, et rejetez un horodatage distant de plus de 300 s de votre
horloge. Répondez 401 sinon. Garder deux clés dans l'ensemble (la nouvelle en
premier) permet de faire une rotation sans interruption : SolidPing signe avec la
première.

### Où tourne le service {#where-the-service-runs}

Le contrôle s'exécute depuis l'endroit où le service est déployé. Faites-le tourner
à côté du worker qui l'appelle (un sidecar sur loopback), sinon les résultats
régionaux cessent d'être vrais. Ses propres appels réseau contournent aussi ce que
SolidPing applique aux contrôles intégrés : le garde-fou de sortie, les tunnels SSH
et `ipVersion`.

Seuls les agents rapportent les types de plugins HTTP au serveur. Un worker cloud ne
le fait pas. Quand `SP_NODE_ROLE` sépare le nœud d'API des workers, chargez le même
dossier de plugins sur le nœud d'API aussi, sinon il ne connaît pas les types et
refuse d'enregistrer leurs contrôles. Le nœud d'API doit aussi joindre le service,
puisqu'il appelle `/validate` quand un contrôle est enregistré.

## Sécurité et limites {#safety-and-limits}

- Les types `exec`, `nagios` et `http` sont toujours `unsafe`, quoi que dise le
  manifeste.
  Sur un déploiement SaaS ils sont désactivés sur les nœuds cloud sauf si
  l'opérateur les liste dans `SP_CHECKERS_ENABLED` (voir [Types de contrôles](/configuration#check-types)) ; les agents de localisation privée les exécutent.
- Une tâche d'un type de plugin ne va qu'à un worker qui a chargé le plugin : les
  workers ajoutent leurs types de plugins à leur rapport de capacités. Enregistrer
  un contrôle de plugin dans une région où aucun worker actif n'a le plugin renvoie
  un avertissement, et la page du contrôle affiche la même raison
  (`regionWarnings`, code `REGION_NO_PLUGIN`) jusqu'à ce qu'un worker avec le plugin
  soit actif là.
- Les énumérations de types de contrôle de la spécification OpenAPI listent
  uniquement les types intégrés. Un client doit accepter un type `x-` non listé :
  le client Go généré et la CLI `sp` le font.
- Chaque résultat est plafonné, quel que soit le protocole : un statut inconnu
  devient `error`, `output` est coupé à 16 KiB et au plus 32 métriques numériques
  sont conservées. Ce qui a été coupé est listé dans `output.truncated`.
- Une exécution reçoit le `timeout` du contrôle (au plus 30 s).

## Exemple complet : le plugin Gopher {#worked-example-the-gopher-plugin}

Le dépôt embarque `plugins/gopher`, un plugin de référence pour Gopher (RFC 1436).
Il n'est pas chargé tant que `SP_PLUGINS_DIR` ne pointe pas vers lui (`make dev` le
fait).

| Clé de configuration | Défaut | Signification |
|---|---|---|
| `host` | requis | Serveur, p. ex. `gopher.acme.com` |
| `port` | `70` | Port TCP |
| `selector` | `""` (menu racine) | Sélecteur à demander |
| `contains` | - | Texte que la réponse doit contenir |

Il se connecte, envoie `selector + "\r\n"` et lit jusqu'à la ligne de terminaison
`.` ou jusqu'à ce que le serveur ferme la connexion. Le contrôle est `down` quand la
connexion échoue, que la réponse est vide, que la première ligne est un élément
d'erreur Gopher (type `3`), ou que `contains` est absent ; `timeout` quand
l'échéance expire ; `up` sinon. Métriques : `bytes` (taille de la réponse) et
`items` (lignes du menu). Le message est la première ligne de la réponse.

## Exemple complet : le plugin Finger {#worked-example-the-finger-plugin}

`x-finger` est le plugin HTTP de référence, pour Finger (RFC 1288). Son handler est
dans `server/internal/plugins/examples/finger` et `server/cmd/plugin-finger` le sert.
Son manifeste se trouve à côté du handler, pas dans le dossier `plugins/` du dépôt,
pour que `make dev` n'essaie jamais de joindre un service qu'il ne démarre pas.

| Clé de configuration | Défaut | Signification |
|---|---|---|
| `host` | requis | Serveur, p. ex. `finger.acme.com` |
| `port` | `79` | Port TCP |
| `user` | `""` (utilisateurs connectés) | Utilisateur à interroger |
| `contains` | - | Texte que la réponse doit contenir |

Il se connecte, envoie `user + "\r\n"` et lit jusqu'à ce que le serveur ferme la
connexion (au plus 64 KiB). Le contrôle est `down` quand la connexion échoue, que la
réponse est vide ou que `contains` est absent ; `timeout` quand l'échéance expire ;
`up` sinon. Métriques : `bytes` et `lines`. Le message est la première ligne de la
réponse. Son `validate` refuse un `user` s'étalant sur plusieurs lignes.

Pour le faire tourner à côté d'un worker :

```bash
export SP_PLUGIN_FINGER_KEYS='[{"id":"2026-10","secret":"'"$(openssl rand -hex 32)"'"}]'
cd server && go run ./cmd/plugin-finger -listen 127.0.0.1:7979 &
mkdir -p /etc/solidping/plugins/finger
cp internal/plugins/examples/finger/manifest.json /etc/solidping/plugins/finger/
SP_PLUGINS_DIR=/etc/solidping/plugins solidping serve
```

Le service et SolidPing lisent le même `SP_PLUGIN_FINGER_KEYS`.
