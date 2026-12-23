---
sidebar_position: 5
title: Client CLI
---

# Client CLI

SolidPing est livré avec un client en ligne de commande, `sp`, pour gérer votre supervision depuis
le terminal ou depuis des scripts et pipelines CI. Il dialogue avec la même API REST que le tableau
de bord, donc tout ce que vous pouvez faire dans l'interface peut aussi être automatisé.

Quand plus personne ne peut se connecter, utilisez le binaire `solidping` du serveur au lieu de `sp` : voir
[Réinitialiser un mot de passe en ligne de commande](/configuration/authentication#resetting-a-password-from-the-command-line).

## Installation {#installing}

Chaque version publie un `sp` précompilé pour macOS, Linux, FreeBSD et Windows, sur Intel et ARM
(plus RISC-V sur Linux), compressé uniquement — `.gz` pour macOS/Linux/FreeBSD, `.zip` pour
Windows — sous des noms sans version (les mêmes URL stables que le serveur utilise), plus un
fichier de sommes de contrôle :

```bash
# Pick your platform: darwin-amd64, darwin-arm64, freebsd-amd64, freebsd-arm64, linux-amd64, linux-arm64, linux-riscv64
curl -sSL -o sp.gz \
  "https://github.com/solidping/solidping/releases/latest/download/sp-linux-amd64.gz"
gunzip -c sp.gz > sp
chmod +x sp
sudo mv sp /usr/local/bin/
sp --version
```

`sp --version` affiche la version du client seule. `sp version` affiche le client et le serveur
côte à côte, avec leurs commits et heures de build, ce qui montre d'un coup d'œil si les deux sont
sur la même version. Ajoutez `--client` pour sauter le serveur, `-o json` pour un script :

```bash
$ sp --url https://solidping.acme.com version
Client:
  Version:   0.44.0
  Commit:    1a2b3c4d
  Git Time:  2026-11-01T10:00:00Z
Server (https://solidping.acme.com):
  Version:   0.43.0
  Commit:    5e6f7a8b
  Git Time:  2026-10-31T10:30:01Z
```

Lorsque le serveur est injoignable, `sp version` affiche quand même la moitié client, puis
l'erreur, et sort avec le code 1.

Ou épinglez une version précise en pointant le même nom de fichier vers le tag de cette version :

```bash
VERSION=0.31.0
curl -sSL -o sp.gz \
  "https://github.com/solidping/solidping/releases/download/v${VERSION}/sp-linux-amd64.gz"
gunzip -c sp.gz > sp
chmod +x sp
```

Sous Windows, téléchargez `sp-windows-amd64.zip` et extrayez-le — l'archive contient un unique
`sp.exe` déjà nommé :

```powershell
Invoke-WebRequest -Uri "https://github.com/solidping/solidping/releases/latest/download/sp-windows-amd64.zip" -OutFile "sp-windows-amd64.zip"
Expand-Archive -Path "sp-windows-amd64.zip" -DestinationPath "."
```

Il n'y a pas de binaire nu à télécharger — chaque archive est livrée compressée. `sp` ne lie que le
registre des contrôles à configuration seule (pas de `client-go`, `go-ora`, `grpc`, `chromedp`,
…), donc le binaire fait environ 32 Mo et l'archive `.gz`/`.zip` environ 12 Mo.

En CI, ou partout où vous préférez ne pas gérer un binaire, utilisez l'image :

```bash
docker run --rm -v "$PWD:/w" -w /w ghcr.io/fclairamb/solidping/sp \
  checks validate config.yaml
```

L'image ne contient que `sp` — elle ne porte pas le serveur — donc elle se télécharge en quelques
secondes.

## Authentification {#authentication}

Connectez-vous une fois et le client conserve votre session :

```bash
sp auth login                  # device flow: approve a one-time code in any browser
sp auth login --with-password  # classic email + password
sp auth login --token pat_...  # save a Personal Access Token created in the dashboard
sp auth me                     # show the current user
sp auth switch-org             # change active organization (session logins only)
sp auth logout
```

Un Personal Access Token, y compris celui que le device flow fabrique, est lié à l'organisation
dans laquelle il a été créé. Il ne peut ni changer d'organisation ni modifier la manière dont votre
compte se connecte (mot de passe, email, 2FA, passkeys) : `sp auth switch-org` sur une connexion
par token le dit. Exécutez à nouveau `sp auth login` et choisissez l'autre organisation sur la page
de consentement, utilisez un token créé dans cette organisation, ou connectez-vous avec
`sp auth login --with-password` pour obtenir une session capable de changer.
Voir
[Les tokens d'API sont liés à une seule organisation](configuration/security.md#api-tokens-are-bound-to-one-organization).

`sp auth login` utilise l'OAuth 2.0 Device Authorization Grant (RFC 8628) : il affiche un court
code à usage unique et une URL de vérification, tente d'ouvrir votre navigateur à cette URL, et
attend que vous approuviez la connexion depuis n'importe quel navigateur où vous êtes déjà
connecté — y compris votre téléphone. Comme rien n'a à revenir vers la machine qui exécute la CLI,
cela fonctionne par SSH, dans des conteneurs et sur des serveurs headless.

Sur la page de consentement, vous choisissez pour quelle organisation est la connexion (lorsque
vous appartenez à plus d'une) ; l'approbation fabrique un Personal Access Token nommé et limité à
cette organisation, que vous pouvez consulter et révoquer depuis
**Account → Tokens**.

La page de consentement montre quand la requête a été ouverte, depuis quelle adresse IP et avec
quel logiciel client. N'approuvez qu'un code que vous venez vous-même d'obtenir de `sp auth
login`. N'approuvez jamais un code que quelqu'un vous a envoyé : n'importe qui peut ouvrir une
requête et la nommer d'après la CLI. Lorsque le code arrive prérempli dans le lien, la page vous
demande d'abord de cocher « I started this sign-in myself ». Chaque approbation vous envoie aussi
un email nommant le client, l'organisation et l'IP du demandeur, avec un lien pour révoquer le
token.

## Commandes courantes {#common-commands}

| Commande | Description |
|---------|-------------|
| `sp checks list` | Lister les contrôles |
| `sp checks get <uid>` | Afficher un contrôle |
| `sp checks add` / `update` / `upsert` | Créer ou modifier des contrôles |
| `sp checks deps` | Gérer les dépendances de contrôles |
| `sp checks remove <uid>` | Supprimer un contrôle |
| `sp checks export` / `import` / `diff` / `validate` | Config-as-code : voir ci-dessous |
| `sp checks import --from uptime-kuma-db <kuma.db>` | Migrer depuis Uptime Kuma 2.x : voir ci-dessous |
| `sp results list` | Lister les résultats de contrôles (avec filtres) |
| `sp incidents list` / `get` | Examiner les incidents et leurs événements |
| `sp events list` | Parcourir le journal des événements d'audit |
| `sp tokens list` / `create` / `revoke` | Gérer les tokens d'API |
| `sp members list` / `add` / `update` / `remove` | Gérer les membres de l'organisation |
| `sp jobs list` / `get` / `create` / `cancel` | Gérer les tâches de fond |
| `sp system get` / `set` / `delete` | Lire et écrire les paramètres système |
| `sp version` | Afficher la version du client et celle du serveur auquel il parle (`--client` saute le serveur) |
| `sp server health` / `version` | Vérifier l'état du serveur |
| `sp mcp` | Servir le point de terminaison MCP sur stdin/stdout pour les clients MCP par commande ([MCP Server](/features/mcp)) |

## Config as Code {#config-as-code}

`sp checks` prend en charge une boucle complète export → édition → validate → dry-run → import →
ré-export pour gérer les contrôles d'une organisation entière comme un seul fichier YAML (ou JSON)
suivi — la même forme que produit l'export du tableau de bord
(`{version, exportedAt, organization, secrets, defaults, checks}`).

```bash
# 1. Export the current state (writes YAML because of the .yaml extension;
#    pass --format explicitly to override, or write .json for the raw JSON).
sp checks export --file config.yaml
#    Add --all-kinds to also export channels, maintenance windows and status
#    pages, which `sp apply` reconciles too (see Config as code).

# 2. Edit config.yaml by hand (or with a script) — add/rename/tune checks.

# 3. Validate the file offline: no token, no network call. Checks document
#    shape, slug/config formats, and the dependency graph.
sp checks validate config.yaml

# 4. Preview what would change against the live organization.
sp checks import config.yaml --dry-run

# 5. Apply it for real.
sp checks import config.yaml

# 6. Re-export and commit, so the tracked file matches live state again.
sp checks export --file config.yaml
```

`sp checks validate` est **le** validateur d'un fichier de configuration SolidPing. Il exécute hors
ligne les propres règles de document du serveur — sans token, sans réseau — pour qu'il ne puisse
pas prendre de retard sur le serveur, comme doit le faire une réimplémentation de ces règles. Il
signale *tous* les problèmes d'un coup, chacun sur une ligne de la forme
`[slug] CODE field: message`, où `CODE` est un identifiant stable que votre pipeline peut mettre en
liste blanche (`REGION_FORMAT`, `UNKNOWN_TYPE`, `INLINED_CREDENTIAL`, `DUPLICATE_SLUG`, …).
Sortie `0` lorsque le fichier est valide, `1` sinon, `2`+ lorsqu'il n'a pas pu être lu. La seule
règle qu'il ne peut pas vérifier hors ligne est l'existence d'une référence `${param:…}` pour votre
organisation — envoyez le fichier à `POST /api/v1/orgs/:org/checks/validate` pour cela, ce que
n'importe quel token de membre peut faire.

`sp checks diff config.yaml` indique si le fichier suivi a divergé de ce que SolidPing détient
actuellement — utile comme contrôle CI après chaque fusion. Il demande au serveur le plan de
réconciliation (un dry run qui ne change rien) et affiche une ligne par contrôle : `create`,
`update` avec les champs qui bougent, `unchanged`, `delete`, `unmanaged`. Il sort `0` en l'absence
de dérive, `1` lorsque le fichier et l'organisation réelle sont en désaccord, et `2`+ en cas
d'erreur (fichier manquant, échec d'authentification, …). `--text` affiche un diff textuel simple à
la place, ce qui arrive aussi automatiquement lorsque votre token ne peut pas calculer un plan ;
là, l'horodatage `exportedAt` est ignoré des deux côtés puisqu'il diffère toujours.

`sp checks import config.yaml --dry-run` répond à la même question en compteurs :
**`0 created, 0 updated, 0 deleted` avec N unchanged signifie que le fichier correspond à
l'instance**. Les orthographes de régions, `expectedStatus` vs `expectedStatusCodes` et les
défauts du document sont normalisés avant la comparaison, donc une différence dans le plan est une
vraie différence.

**L'import ne supprime jamais.** `sp checks import` est un upsert idempotent indexé sur le `slug`
de chaque contrôle : un contrôle présent dans SolidPing mais absent du fichier est laissé
intact. Si un contrôle a été retiré du fichier volontairement, supprimez-le explicitement avec
`sp checks remove`, ou utilisez `sp apply --prune` (une commande séparée de réconciliation
déclarative) pour une sémantique de suppression par absence. Partez toujours d'un
`sp checks export` frais avant toute édition manuelle, pour que le fichier reflète l'état réel.

`sp checks import --from <source> <file>` convertit un fichier **tiers** plutôt qu'un document
d'export SolidPing — aujourd'hui la seule source est `uptime-kuma-db`, pour migrer hors de
[Uptime Kuma](/features/migrate/from-uptime-kuma). Le fichier est lu et converti sur votre
machine ; seules les définitions de contrôles résultantes sont envoyées, jamais le fichier source
lui-même. Contrairement à l'import simple, `--from` **prévisualise par défaut** (l'entrée est un
fichier qu'un autre produit a écrit, et la liste d'avertissements est l'essentiel) — passez
`--apply` pour écrire :

```bash
sp checks import --from uptime-kuma-db ./data/kuma.db            # preview only
sp checks import --from uptime-kuma-db ./data/kuma.db --apply    # create/update
```

`sp checks export` choisit son format de sortie via `--format yaml|json`, par défaut l'extension de
`--file` (`.yaml`/`.yml` → YAML, tout le reste y compris stdout → JSON). La sortie YAML préserve
l'ordre des champs du document — deux exports d'un état réel inchangé produisent des fichiers
identiques octet par octet, donc les diffs dans le contrôle de version ne montrent que de vrais
changements. `--format gatus` écrit à la place un `config.yaml` Gatus prêt à l'emploi : voir
[Quitter SolidPing](./features/migrate/leaving-solidping.md).

## Secrets : paramètres et références {#secrets-parameters-and-references}

Un fichier de configuration suivi ne doit pas porter de mots de passe. Partout où une configuration
de contrôle prend une chaîne, écrivez une référence — `${param:KEY}` pour une valeur que SolidPing
stocke pour votre organisation, `${env:NAME}` pour une valeur que la machine exécutant le contrôle
détient dans son environnement :

```yaml
checks:
  - slug: sso-login
    name: SSO login
    type: http
    config:
      url: https://sso.acme.com/token
      method: POST
      body: "grant_type=password&username=probe&password=${param:sso-authtest-password}"
```

Gérez les paramètres que le fichier référence avec `sp params` :

```bash
sp params set sso-authtest-password 'hunter2'   # secret by default
sp params set region-label paris --public       # a plain, readable setting
sp params list                                  # secret values are never shown
sp params get sso-authtest-password             # key, flag and timestamp — no value
sp params delete sso-authtest-password
```

Un paramètre secret est **en écriture seule** : rien ne relit la valeur, donc en faire tourner un
revient simplement à le redéfinir sous la même clé — chaque contrôle qui le référence continue de
fonctionner sans modification du fichier. La valeur est résolue au moment où le contrôle
s'exécute, jamais stockée dans le contrôle : `sp checks export` vous rend la référence que vous
avez écrite, donc la boucle ci-dessus fait un aller-retour inchangé.

Si une référence ne peut pas être résolue, `sp checks import` et `sp apply` refusent le fichier
entier (y compris en `--dry-run`) plutôt que de le stocker, et un paramètre supprimé plus tard
fait passer le contrôle en rouge avec `unresolved secret reference: param:…` au lieu de sonder
discrètement avec le texte littéral.

`${env:}` se résout sur le processus qui exécute le contrôle — pour un contrôle épinglé à une
localisation privée, c'est l'environnement propre de l'agent, pas celui du serveur. C'est utile
pour des identifiants par région, et à retenir lorsqu'une valeur semble manquer.

### `${env:}` ne lit que les variables en liste blanche {#env-allowlist}

`${env:NAME}` ne se résout que pour un nom que l'opérateur a listé dans
`SP_CHECK_ENV_ALLOWLIST` (séparés par des virgules) sur le processus qui exécute le contrôle. La
liste est vide par défaut, donc `${env:}` ne résout rien tant que vous ne l'avez pas définie :

```bash
SP_CHECK_ENV_ALLOWLIST=SP_ACME_API_TOKEN,SP_ACME_DB_PASSWORD
```

Sans la liste, quiconque est autorisé à écrire une configuration de contrôle pourrait faire lire à
un contrôle les propres secrets du serveur (son secret JWT, son URL de base de données) et les
envoyer vers une cible de son choix.

- La sauvegarde d'un contrôle (create, update, clone, `sp checks import`, `sp apply`,
  `--dry-run` compris) refuse un `${env:NAME}` dont le nom n'est **pas** listé par le serveur,
  avec `VALIDATION_ERROR`. Create, update et clone vérifient seulement le nom, donc un nom listé
  est accepté même si le serveur ne le définit pas (il peut être défini sur l'agent qui exécute le
  contrôle). `sp checks import` et `sp apply` résolvent aussi la référence côté serveur, et refusent
  une variable listée mais non définie exactement comme une non listée, pour que leur erreur ne vous
  dise jamais si une variable existe.
- À l'exécution, un nom que le processus exécutant ne liste pas fait passer le contrôle en rouge
  avec `unresolved secret reference: env:NAME`. La référence littérale n'est jamais envoyée à la
  cible.
- Un contrôle épinglé à une localisation privée exige que le nom soit listé sur le serveur (pour
  pouvoir être sauvegardé) **et** sur cet agent (pour qu'il s'y résolve). Chaque agent lit son
  propre `SP_CHECK_ENV_ALLOWLIST`.
- Préférez `${param:…}` pour tout ce qu'une organisation doit gérer elle-même : les paramètres sont
  limités à l'organisation et n'exigent aucun changement du serveur.
- Pour la manière dont cela se manifeste dans un flux `sp apply`, voir
  [Config as code](/features/config-as-code).

:::warning Mise à niveau vers une version avec la liste blanche
Les contrôles existants conservent leurs références `${env:NAME}`, mais celles-ci cessent de se
résoudre tant que le nom n'est pas listé : chaque contrôle concerné passe en rouge avec
`unresolved secret reference: env:NAME` à sa prochaine exécution. Si vous utilisez `${env:}`,
définissez `SP_CHECK_ENV_ALLOWLIST` sur le serveur et sur chaque agent de localisation privée
avant ou juste après la mise à niveau. Aucune migration n'est nécessaire.

Sur un déploiement où des utilisateurs non fiables peuvent créer des contrôles (inscription
ouverte), l'environnement du serveur était joignable via `${env:}` avant ce changement : pensez à
faire tourner les clés de signature (`solidping signing-keys rotate`), les identifiants de la base de données et la clé maîtresse de
chiffrement.
:::

## Formats de sortie {#output-formats}

Le client peut afficher des tableaux lisibles par l'humain ou une sortie lisible par la machine
pour le scripting :

```bash
sp checks list --output json
sp results list --output jsonl
```

## Vue en direct (`--watch`) {#live-view---watch}

`sp checks list` et `sp incidents list` acceptent `--watch` pour garder le tableau à jour. Cela se
combine avec leurs autres drapeaux (`--with-last-result`, `--internal`, `--all`, `--check`,
`--state`, …).

```bash
sp checks list --with-last-result --watch
sp incidents list --state active --watch
```

La commande s'abonne au socket en direct de l'organisation (`/api/v1/orgs/<org>/events/ws`),
refetch quand le serveur signale un changement (les salves sont fusionnées, 500 ms) et redessine
l'écran. L'en-tête montre l'heure du dernier rafraîchissement et `live`. Si le socket se coupe, le
client se reconnecte avec un backoff exponentiel (jusqu'à 30 s) ; s'il ne peut pas du tout être
utilisé (serveur plus ancien, poignée de main refusée), il interroge toutes les 10 s et l'en-tête
affiche `polling`. Appuyez sur Ctrl-C pour quitter (statut 0).

### Instantanés en flux (`--watch -o jsonl`) {#streaming-snapshots---watch--o-jsonl}

Avec `--output jsonl`, l'écran n'est pas effacé : chaque rafraîchissement écrit une ligne flushée
sur stdout, un instantané complet de la liste :

```json
{"refreshedAt":"2026-11-27T18:40:00Z","source":"live","data":[...]}
```

`source` vaut `live` ou `polling`, et `data` est le même tableau que renvoie la sortie
`json`/`jsonl` sans watch, donc `sp checks list --watch -o jsonl | jq` fonctionne. Les avis de
connexion (reconnexion, retour au polling) et les erreurs de rafraîchissement vont sur stderr,
jamais sur stdout.

`--watch --output json` échoue immédiatement (un document unique joliment imprimé ne peut pas être
diffusé en flux) : utilisez `jsonl`.

## Configuration {#configuration}

Le client se configure via des variables d'environnement préfixées `SOLIDPING_` :

| Variable | Défaut | Description |
|----------|---------|-------------|
| `SOLIDPING_CONFIG` | `~/.config/solidping/settings.json` | Chemin du fichier de configuration / session |
| `SOLIDPING_URL` | - | Remplacement de l'URL du serveur |
| `SOLIDPING_ORG` | - | Remplacement de l'organisation |
| `SOLIDPING_OUTPUT` | `text` | Format de sortie : `text`, `json`, `jsonl` |
| `SOLIDPING_VERBOSE` | `false` | Journalisation verbeuse |
| `SOLIDPING_EMAIL` | - | Email pour un `auth login` non interactif |
| `SOLIDPING_PASSWORD` | - | Mot de passe pour un `auth login` non interactif |

Cela rend le client pratique en CI : définissez `SOLIDPING_URL`, `SOLIDPING_EMAIL` et
`SOLIDPING_PASSWORD` (ou utilisez un token) et exécutez directement les commandes `sp`.
