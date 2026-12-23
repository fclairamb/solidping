---
sidebar_position: 11
title: Localisations privées et agents
---

# Localisations privées et agents déportés

Supervisez une infrastructure qui **n'est pas joignable depuis les workers cloud de SolidPing** —
réseaux privés, datacenters on-prem, services internes à un VPC — en exécutant un
**agent déporté à l'échelle de l'organisation** à l'intérieur de votre propre réseau.

Propriétés clés :

- **WebSocket sortant uniquement** — l'agent appelle le serveur SolidPing ;
  aucun port entrant, aucun VPN, compatible pare-feu.
- **Enrôlement à usage unique** — l'agent s'enrôle avec un jeton `spe_` à usage unique,
  génère ses propres paires de clés localement, et n'envoie que les moitiés publiques au
  serveur. Le serveur ne stocke jamais un identifiant d'agent utilisable.
- **Pas d'accès aux données de l'organisation** — le protocole de l'agent est exactement
  *réclamer du travail / soumettre des résultats* : tâches de contrôles, listages des
  contrôles avec la découverte activée (les listages LAN seulement lorsque son
  opérateur le permet) et crawls. Il ne peut pas lire la configuration,
  lister les contrôles ni toucher à aucune autre donnée de l'organisation, et le serveur le
  garantit — il ne fait pas confiance à l'agent.
- **Conscient des versions** — un agent ne reçoit que les types de contrôles qu'il déclare savoir
  exécuter, de sorte qu'un agent plus ancien qu'un nouveau type de contrôle ne fait jamais échouer
  ses contrôles ; le formulaire de contrôle avertit lorsque les agents d'une localisation ont
  besoin d'une mise à niveau.
- **Identifiants scellés par région** — les secrets des contrôles qui ciblent *uniquement* votre
  localisation privée sont chiffrés (avec [age](https://age-encryption.org)
  X25519) pour les clés publiques de vos agents **au moment de l'écriture**. Le serveur ne peut
  pas les déchiffrer ensuite.
  Pour que le serveur ne les voie jamais, scellez-les dans votre navigateur :
  [secrets scellés dans le navigateur](./browser-sealed-secrets.md).

:::tip Exécutez-le sur un téléphone
L'agent existe aussi en application Android : un téléphone de rechange sur votre Wi-Fi, le LAN du
bureau ou en données mobiles devient une localisation privée. Voir [Application agent Android](./android-agent.md).
:::

:::note Votre propre worker
Le protocole de l'agent est documenté : pour exécuter des contrôles depuis une pile qui vous
appartient au lieu du binaire `solidping`, voir
[Protocole WebSocket de l'agent](/internal/agent-websocket-protocol).
:::

## 1. Créer une localisation privée {#1-create-a-private-location}

Dans le tableau de bord : **Organization → Private locations → Add location**. Une
localisation est une région privée de l'organisation avec un slug tel que `dc1` ; son identité de
région est `@<slug>` (p. ex. `@dc1`) — relative à l'organisation, puisque l'organisation est déjà
impliquée par l'URL et par chaque ligne qui la stocke, de sorte que **renommer votre
organisation ne casse jamais une localisation privée**. Les workers cloud ne peuvent
structurellement jamais correspondre à une région `@…` — les localisations privées sont desservies
exclusivement par vos agents.

> L'orthographe plus ancienne entièrement qualifiée `@<org>/<slug>` est toujours acceptée en
> entrée (pour le slug actuel ou précédent de votre organisation) et est normalisée ; les
> installations existantes sont réécrites automatiquement lors de la mise à niveau.

## 2. Générer un jeton d'enrôlement {#2-mint-an-enrollment-token}

Sur la ligne de la localisation, générez un **jeton d'enrôlement** (`spe_…`). Il est affiché
**exactement une fois** (le serveur ne stocke que son haché), enrôle **exactement un
agent**, et expire après 24 heures par défaut.

### Ou ajouter un petit appareil par son code {#or-add-a-small-device-by-its-code}

*Depuis la v0.78.* Une petite carte comme un ESP32 se configure depuis un téléphone, avec un code de
configuration au lieu d'une commande de conteneur :

1. Sur le téléphone, ouvrez **Emplacements privés → Inscrire un agent**, choisissez l'emplacement et
   sélectionnez **Obtenir un code de configuration**, puis **Copier le code de configuration**.
2. Si la carte a déjà été configurée, maintenez son bouton 5 secondes, jusqu'à ce que sa lumière bleue
   reste allumée.
3. Dans les réglages Wi-Fi du téléphone, rejoignez le réseau de la carte, `SolidPing-XXXX`. Sa page de
   configuration s'ouvre.
4. Choisissez votre Wi-Fi, saisissez son mot de passe, collez le code dans le champ **Setup code** et sélectionnez
   **Connect**. La carte se connecte avant que son propre réseau ne se ferme.

Le code de configuration contient l'adresse de votre serveur et un jeton d'inscription : il inscrit un
appareil, une seule fois, dans les 24 heures. Configurez de nouveau une carte avec un nouveau code pour la
changer d'emplacement, ou pour la remettre en service après l'avoir révoquée.

Sans code de configuration, la carte affiche un **code d'appareil** comme `7K3M-Q9WD-2HXA` une fois connectée
à votre Wi-Fi, et un lien à copier. Ouvrez le lien dans votre navigateur, choisissez l'emplacement, vérifiez
que le code est bien celui de votre carte et sélectionnez **Ajouter l'appareil**. Vous pouvez aussi saisir le
code dans **Inscrire un agent**. Une carte qui attend depuis plus de 10 minutes interroge le serveur de moins
en moins souvent, jusqu'à une fois par jour : appuyez une fois sur son bouton pour qu'elle le fasse aussitôt.

N'entrez que le code d'un appareil qui vous appartient : l'appareil derrière ce code rejoint votre
emplacement privé. Un appareil compte comme un agent, et ne reçoit jamais de vérification qui a
des identifiants enregistrés. Pour le retirer, révoquez-le dans la liste des agents.

## 3. Exécuter l'agent {#3-run-the-agent}

L'agent est le conteneur SolidPing standard en mode agent — pas de binaire séparé, pas de base de
données. (Sur Android, installez plutôt l'[application agent Android](./android-agent.md)
et collez le jeton à cet endroit.)

Avec Docker :

```bash
docker run -d --name solidping-agent \
  --restart unless-stopped \
  -v agent-data:/data \
  -e SP_NODE_ROLE=agent \
  -e SP_AGENT_SERVER_URL=https://solidping.example.com \
  -e SP_AGENT_ENROLLMENT_TOKEN=spe_… \
  solidping.example.com/solidping:current
```

`solidping.example.com/solidping:current` est servi par votre serveur SolidPing
lui-même et se résout toujours vers l'image de **la version du serveur lui-même** (voir
[Garder les agents sur la version du serveur](#keeping-agents-on-the-servers-version)).
Si vous préférez épingler une image, utilisez le tag correspondant à votre serveur, p. ex.
`ghcr.io/fclairamb/solidping:0.54.0` — pas `:latest`, qui fait tourner des agents plus récents
qu'un serveur que vous auriez épinglé. Les snippets du tableau de bord remplissent la bonne
référence pour vous.

Au premier démarrage, l'agent :

1. génère une **paire de clés d'identité Ed25519** (utilisée pour signer chaque reconnexion)
   et une **paire de clés de chiffrement X25519** (les identifiants sont scellés pour elle),
2. se connecte avec le jeton d'enrôlement et s'enrôle (le jeton est consommé de manière
   atomique — il ne peut jamais enrôler un second agent),
3. persiste son identité dans `/data/agent-keys.json` (`SP_AGENT_KEYS_FILE`,
   mode `0600`).

L'agent journalise le *chemin* qu'il a écrit, jamais les clés elles-mêmes : ce fichier contient
le matériel de clé privée qui authentifie l'agent et déchiffre tout identifiant scellé pour lui,
et le stdout du conteneur finit dans votre agrégateur de logs.

Chaque connexion ultérieure s'authentifie avec une signature Ed25519 sur
`method|requestURI|timestamp|nonce|sha256(body)` (±5 minutes de dérive d'horloge tolérées,
protégé contre le rejeu) — il n'y a aucun jeton bearer à voler, et la base de données ne
détient que des clés publiques.

### Contrôles Docker via le socket local {#docker-checks-through-the-local-socket}

Pour exécuter des [contrôles Docker](./check-types.md#docker) contre le démon de l'hôte de
l'agent, montez son socket et ajoutez le groupe du socket : l'image s'exécute avec l'uid
`65532`, qui ne peut pas ouvrir seul un socket `root:docker` en `0660`.

```bash
docker run -d --name solidping-agent \
  --restart unless-stopped \
  -v agent-data:/data \
  -v /var/run/docker.sock:/var/run/docker.sock:ro \
  --group-add "$(stat -c %g /var/run/docker.sock)" \
  -e SP_NODE_ROLE=agent \
  -e SP_AGENT_SERVER_URL=https://solidping.example.com \
  -e SP_AGENT_ENROLLMENT_TOKEN=spe_… \
  solidping.example.com/solidping:current
```

Dans Docker Compose, cela donne `group_add: ["<gid>"]`, avec le gid issu de
`stat -c %g /var/run/docker.sock`.

### Récupérer la valeur de `SP_AGENT_KEYS` {#getting-the-sp_agent_keys-value}

L'identité est générée **dans le conteneur au premier démarrage**. Lisez-la une fois, gardez-la
dans votre magasin de secrets, et injectez-la comme `SP_AGENT_KEYS` : l'agent ne détient alors
aucun état local, si bien que son pod ou son conteneur peut être replanifié, redémarré ou
reconstruit librement.

La lecture est le seul passage délicat, car l'étape d'exécution de l'image de l'agent est
distroless (`gcr.io/distroless/static-debian13:nonroot`) : pas de shell, pas de
`base64`, pas de `tar`. Cela élimine les commandes qui ressemblent au premier réflexe :

- `kubectl exec … base64 …` échoue : `exec: "base64": executable file not found
  in $PATH`.
- `kubectl cp` échoue aussi — il transmet la copie via `tar` exécuté **à l'intérieur du
  conteneur**, et distroless ne l'embarque pas davantage.
- `fly ssh console` nécessite `hallpass` cuit dans l'image ; il n'y est pas.

La réponse est dans tous les cas la même : lisez le fichier depuis un endroit **autre que le
conteneur de l'agent**.

**Kubernetes** — effectuez le premier démarrage dans un Pod jetable qui partage un
`emptyDir` avec un sidecar `alpine` ordinaire, puis lisez le fichier depuis le
*sidecar*. Le tuyauter directement dans le Secret garde le matériel de clé hors de votre terminal
comme hors des logs :

```bash
kubectl exec solidping-agent-enroll -c extract \
  -- sh -c "base64 /data/agent-keys.json | tr -d '\n'" \
  | kubectl create secret generic solidping-agent-keys --from-file=keys=/dev/stdin
```

Le Pod d'enrôlement qui l'accompagne est dans [Kubernetes](#kubernetes) ci-dessous.

**Docker** — `docker cp` lit
le système de fichiers du conteneur depuis le côté démon — il n'exécute rien
à l'intérieur du conteneur, de sorte que l'absence de shell/`base64`/`tar` n'a pas d'importance :

```bash
# straight from the daemon — no shell or tar needed inside the container
docker cp <container>:/data/agent-keys.json - | tar -xO | base64 -w0

# or, against a named volume with no running container at all:
docker run --rm -v agent-data:/data alpine base64 -w0 /data/agent-keys.json
```

**En dernier recours — `SP_AGENT_PRINT_KEYS=true`.** Si rien de ce qui précède n'est
possible, démarrez l'agent une fois avec `SP_AGENT_PRINT_KEYS=true`. Il affiche l'identité en
base64 sur stdout à l'intérieur d'une bannière `!!! PRIVATE KEY MATERIAL !!!` —
c'est-à-dire dans ce qui agrège vos logs de conteneurs. Copiez-la dans votre magasin de secrets,
puis désélectionnez la variable et redémarrez — et considérez l'agent comme compromis
(révoquez-le et réenrôlez-le) si cette sortie a été conservée par un collecteur de logs.

### Variables d'environnement {#environment-variables}

| Variable | Défaut | Objectif |
|---|---|---|
| `SP_NODE_ROLE` | — | Défini à `agent` pour activer le mode agent. Implicite lorsque `SP_AGENT_ENROLLMENT_TOKEN` ou `SP_AGENT_KEYS` est défini et qu'aucun rôle n'est donné |
| `SP_AGENT_SERVER_URL` | `https://solidping.io` | URL de base du serveur SolidPing |
| `SP_AGENT_ALLOW_INSECURE_SERVER` | `false` | L'agent refuse une URL de serveur en `http://` en clair (TLS est la seule preuve de l'identité du serveur), sauf pour `localhost`/loopback. Définissez `true` pour l'accepter sur un réseau de confiance : un avertissement est journalisé à chaque démarrage et le re-wrap par les pairs est désactivé sauf si `SP_AGENT_REWRAP_ENABLED=true` est défini |
| `SP_AGENT_ENROLLMENT_TOKEN` | — | Jeton `spe_` à usage unique (premier lancement uniquement). Si le serveur ne connaît plus l'identité persistée (l'agent a été supprimé), l'agent s'enrôle à nouveau avec ce jeton |
| `SP_AGENT_KEYS_FILE` | `/data/agent-keys.json` | Où l'identité JSON est persistée |
| `SP_AGENT_KEYS` | — | Identité JSON en base64 pour les déploiements uniquement par variables d'environnement (l'emporte sur le fichier) |
| `SP_AGENT_NAME` | hostname | Nom d'affichage montré dans le tableau de bord, envoyé à l'enrôlement. Renommez l'agent plus tard avec l'icône crayon sur la page Private locations |
| `SP_NODE_NAME` | hostname | Épingle l'identité du worker. Sans lui, le slug du worker est dérivé du hostname (tronqué), de sorte qu'un pod qui reçoit un nouveau nom à chaque redémarrage atterrit sur une nouvelle ligne `workers` à chaque fois |
| `SP_EGRESS_ALLOW_PRIVATE` | `true` sur un agent | Si les contrôles peuvent atteindre des adresses non publiques. Un agent existe pour atteindre votre réseau privé, donc il les autorise sauf si vous définissez `false`. Voir [Politique d'egress](/configuration/egress-policy) |
| `SP_AGENT_DISCOVERY_ENABLED` | `false` | Permet à cet agent d'exécuter les listages des [contrôles `lan-scan`](#scan-the-locations-network). Ne le définissez jamais sur un agent système |
| `SP_AGENT_DISCOVERY_CIDRS` | — | Préfixes IPv4 séparés par des virgules qu'un listage LAN peut sonder, p. ex. `10.0.0.0/8,192.168.0.0/16`. Requis lorsque la découverte est activée |
| `SP_AGENT_CHECK_DISCOVERY_ENABLED` | `true` | Permet à cet agent de lister ce que contiennent les cibles de ses contrôles, pour les contrôles avec la [découverte depuis un contrôle](./discovery.md#from-a-check) activée. Avec `false`, l'agent ne déclare plus la capacité `check-discovery` : les listages de la localisation attendent un autre agent, ou affichent `no_capable_worker` |
| `SP_AGENT_REWRAP_ENABLED` | `true` | Permet à cet agent de [re-sceller les secrets scellés](./browser-sealed-secrets.md#re-sealing-on-an-agent) pour les destinataires que le serveur envoie. Définissez `false` sur chaque agent d'une localisation pour tenir le serveur entièrement hors de cette boucle |
| `SP_AGENT_IGNORE_VERSION_DRIFT` | `false` dans l'image conteneur, `true` pour un binaire | Épingle cet agent à la version qu'il exécute : il indique au serveur qu'il ne se met pas à niveau automatiquement et ignore les demandes de mise à niveau. Il signale toujours sa version, de sorte qu'il conserve son badge « Drifted », étiqueté « Pinned ». Voir [Garder les agents sur la version du serveur](#keeping-agents-on-the-servers-version) |
| `SP_AGENT_SELF_UPDATE` | `auto` | Lors d'une demande de mise à niveau, télécharger le binaire de publication du serveur, le vérifier et l'exécuter sur place au lieu de simplement quitter. `auto` le fait sur Docker et Podman, `true` partout (Kubernetes inclus), `false` jamais. Voir [Auto-mise à niveau](#self-update) |
| `SP_AGENT_UPDATE_DIR` | `solidping-updates` à côté du fichier de clés (`/data/solidping-updates` dans l'image), sinon `<répertoire de cache utilisateur>/solidping/updates` | Où un agent qui se met à niveau seul garde les binaires qu'il a téléchargés (deux au plus). Doit appartenir à l'utilisateur de l'agent et ne pas être inscriptible au groupe ou au monde (jamais `/tmp`), sinon l'auto-mise à niveau retombe sur un redémarrage. Seul un binaire que l'agent a téléchargé lui-même, avec son `.sha256`, est démarré |
| `SP_AGENT_WRAPPER_NAME` | non défini | Défini par une application qui lance le binaire de l'agent et possède son cycle de vie, comme l'application Android (`android`). Affiché à côté du système de l'agent sur les pages des agents. Laissez-le non défini pour un binaire, un conteneur ou un service que vous exécutez vous-même |
| `SP_AGENT_WRAPPER_VERSION` | non défini | La propre version de cette application (pas celle de l'agent), affichée avec son nom. Ignorée sans `SP_AGENT_WRAPPER_NAME` |
| `SP_AGENT_OS_NAME` | le `PRETTY_NAME` de la distribution (Linux) | Remplace le nom d'OS que l'agent signale, pour un hôte où il ne peut pas le lire (Android n'a pas `/etc/os-release`) |
| `SP_AGENT_MAX_IDLE` | non défini | Le plus long silence que l'agent accepte sur sa connexion, comme une durée (`4m`) ou des secondes (`240`). Le serveur applique entre 25 s et 30 min, et considère l'agent hors ligne après 5 fois la fenêtre (au moins 5 min) ; la page Private Locations montre les deux. Lorsqu'il est défini, l'agent et le serveur n'échangent du trafic que lorsqu'il y a quelque chose à dire ou que la fenêtre est écoulée : un agent inactif envoie une réclamation par fenêtre au lieu de pings toutes les 25 s, une réclamation par minute et un sondage de tâches toutes les 15 s. Les nouvelles tâches lui parviennent toujours immédiatement (le serveur pousse un indice), mais un indice manqué ou une nouvelle tâche de worker peut attendre jusqu'à une fenêtre. Destiné aux agents sur des liens mesurés ou alimentés par batterie, comme un téléphone |
| `SP_AGENT_PRINT_KEYS` | `false` | Affiche le **matériel de clé privée** de l'agent sur stdout — uniquement pour l'amorçage explicite (honori à chaque démarrage) ; désélectionnez-le ensuite |
| `SP_SERVER_LISTEN` | `:4000` | Seul son port est utilisé : l'agent répond à son [healthcheck de conteneur](#container-healthcheck) sur `127.0.0.1` à ce port |

**Le signalement de version ne nécessite aucune configuration.** Chaque agent signale
automatiquement sa propre version de build à la connexion et à chaque réclamation — il n'y a
aucune variable d'environnement à définir. Si la version d'un agent dérive jamais de celle du
serveur auquel il parle, cela apparaît sous **Server → Agents** (superadmin) ou sur la page
**Private locations** de cette organisation sous la forme d'un badge ambre « Drifted » à côté
de l'agent, de sorte qu'identifier un déploiement obsolète ne signifie plus se connecter à chaque
machine une par une. Un agent antérieur à cette fonctionnalité apparaît simplement comme
« unknown » — jamais comme dérivé. Un agent dérivé est également invité à se mettre à niveau,
voir ci-dessous.

### Healthcheck de conteneur {#container-healthcheck}

Le `HEALTHCHECK` de l'image exécute `solidping healthcheck` toutes les 30 secondes. Un
agent y répond sur `127.0.0.1:4000` uniquement (rien n'est publié) : sain tant qu'il est connecté
à son serveur, malade après environ 90 secondes sans cette connexion. Les agents jusqu'à 0.54.1
n'avaient pas cet endpoint et apparaissaient toujours comme malades dans Docker.

Si un autre processus utilise déjà ce port sur le même namespace réseau (par
exemple un serveur SolidPing à côté de l'agent avec `network_mode: host`), l'agent journalise
`Health listener not started` et continue de s'exécuter : définissez
`SP_SERVER_LISTEN` sur un port libre, ou désactivez le healthcheck.

### Garder les agents sur la version du serveur {#keeping-agents-on-the-servers-version}

Lorsqu'un agent signale une version plus ancienne que celle du serveur, celui-ci lui demande de
se mettre à niveau : l'agent cesse de réclamer des contrôles, termine ceux qu'il exécute, ferme
sa connexion et **quitte avec le statut 0**. Ce qui le supervise (kubelet, Docker, systemd) le
redémarre, et avec la référence d'image ci-dessous il revient sur la version du serveur.

- **Un agent par localisation à la fois.** Le serveur attend que cet agent se
  reconnecte sur sa version (jusqu'à 10 minutes) avant de solliciter le suivant, de sorte qu'une
  localisation avec plusieurs agents continue d'exécuter des contrôles pendant tout ce temps. Une
  localisation avec un seul agent est mise à niveau elle aussi, avec une courte interruption le
  temps de son redémarrage. Un agent qui ne revient pas à temps est journalisé en WARN et le
  suivant est sollicité.
- **Une demande par version de serveur.** Un agent qui redémarre et revient sur
  son ancienne version (un tag épinglé tel que `:0.59.0`, ou un redémarrage qui réutilise
  l'image déjà présente sur la machine) n'est pas sollicité à nouveau tant que la version du
  serveur ne change pas, et l'agent suivant est sollicité immédiatement. Il redémarre une fois
  pour rien, au plus, par mise à niveau du serveur.
- **Les agents plus anciens que la v0.54** ne connaissent pas la demande de mise à niveau : le
  serveur ne leur en envoie jamais une et les ignore dans le déploiement. Mettez-les à niveau à la
  main une fois (retéléchargez l'image et redémarrez-les) ; à partir de là, ils suivent le
  serveur.
- **Les agents plus récents que le serveur sont laissés tranquilles** : redémarrer ne peut pas
  ramener un agent à une version plus ancienne, donc le serveur ne demande pas. Un
  agent à jour ignore aussi une demande vers une version qui n'est pas plus récente que la sienne
  (un serveur plus ancien peut encore en envoyer une). Un tel agent conserve le badge « Drifted »
  jusqu'à ce que le serveur rattrape. Pour ramener les agents avec le serveur, recréez-les sur son
  image.
- **Les builds de développement sont laissés tranquilles** : rien ne se passe lorsque le serveur
  ou l'agent est un build non tagué (`dev`), ou un build dont la version ne peut pas être
  comparée.
- **Le désactiver** : définissez `SP_AGENTS_AUTO_UPGRADE=false` sur le **serveur**. Cela
  s'applique à tous les agents, localisations privées et agents exploités par la plateforme
  inclus.
- **Épingler un agent** : définissez `SP_AGENT_IGNORE_VERSION_DRIFT=true` sur
  l'**agent** (par exemple pendant que vous testez une publication sur une machine). Le serveur
  ne lui demande jamais de se mettre à niveau et l'ignore dans le déploiement, de sorte qu'il ne
  fait jamais attendre les autres agents de sa localisation. La dérive reste visible : un
  avertissement dans le log du serveur et le badge « Drifted », avec une étiquette « Pinned » à
  côté.

L'image doit être re-téléchargée lorsque l'agent redémarre, c'est à cela que sert le registre du
serveur lui-même :

- **Le registre** répond à la racine de l'hôte de votre serveur :
  `<server-host>/solidping:current`. Il nécessite HTTPS (Docker et containerd
  refusent un registre en HTTP pur) et la racine de l'hôte : un serveur publié sous un préfixe de
  chemin ne peut pas le servir, épinglez donc `ghcr.io/fclairamb/solidping:<version>` dans ce cas.
  À partir du premier téléchargement, il conserve l'image de la version du serveur lui-même dans le
  [stockage de fichiers](../configuration/file-storage.md#what-it-holds) du serveur, de sorte que les agents peuvent redémarrer pendant que `ghcr.io` est en panne. Une publication
  épinglée de la même version mineure ou de la précédente est également conservée, après son
  premier téléchargement (au plus une nouvelle par heure). Les tags plus anciens sont récupérés
  depuis `ghcr.io`, leurs couches téléchargées directement depuis le CDN de GitHub.
- **Pas un conteneur (un binaire, un service systemd)** : redémarrer exécute à nouveau le même
  binaire, de sorte qu'une mise à niveau ne peut pas fonctionner, et un superviseur qui ne
  redémarre qu'en cas d'échec (le `Restart=on-failure` de systemd) laisserait l'agent arrêté. Un
  agent binaire est donc épinglé par défaut : il ignore les demandes de mise à niveau et continue
  de s'exécuter. Mettez-le à niveau à la main en même temps que le serveur, ou exécutez-le depuis
  `<server-host>/solidping:current` comme ci-dessus pour qu'il suive le serveur tout seul. L'image
  définit `SP_RUNS_IN_IMAGE=true`, ce qui permet à l'agent de distinguer les deux cas.
- **Kubernetes** : utilisez `imagePullPolicy: Always` (comme dans les manifests ci-dessous).
  Le kubelet re-télécharge `current` à chaque redémarrage du conteneur, si bien que quitter
  suffit.
- **Docker / Docker Compose** : une politique de redémarrage (`unless-stopped`, `always`)
  redémarre le conteneur **sur l'image déjà présente sur la machine** — il ne télécharge jamais.
  Utilisez `restart: unless-stopped` ou `always` (pas `on-failure` : l'agent
  quitte avec 0 ; sans aucune politique, comme dans un `docker run` nu, la première demande de
  mise à niveau arrête l'agent définitivement) et ajoutez un outil de mise à jour qui télécharge la nouvelle image, par exemple un timer
  systemd à côté de votre `docker-compose.yml` :

  ```ini
  # /etc/systemd/system/solidping-agent-update.service
  [Unit]
  Description=Pull and restart the SolidPing agent on a new image

  [Service]
  Type=oneshot
  WorkingDirectory=/opt/solidping-agent
  ExecStart=/usr/bin/docker compose pull
  ExecStart=/usr/bin/docker compose up -d
  ```

  ```ini
  # /etc/systemd/system/solidping-agent-update.timer
  [Unit]
  Description=Check for a new SolidPing agent image

  [Timer]
  OnBootSec=5min
  OnUnitActiveSec=15min

  [Install]
  WantedBy=timers.target
  ```

  ```bash
  sudo systemctl enable --now solidping-agent-update.timer
  ```

  `docker compose up -d` ne recrée le conteneur que si l'image téléchargée a changé, de sorte que
  le timer est sans effet le reste du temps. L'assistant d'enrôlement montre le même timer sous la
  forme d'une commande à copier-coller dans son onglet docker compose.

  Un conteneur démarré avec un simple `docker run` n'a pas d'outil de mise à jour : il reste sur
  sa version jusqu'à ce que vous téléchargiez l'image et recréiez le conteneur à la main.
  Passez-le à Docker Compose pour suivre le serveur tout seul.

#### Auto-mise à niveau {#self-update}

Sans un tel timer, un agent Docker ou Podman sollicité pour une mise à niveau reviendrait sur son
ancienne image. Donc par défaut (`SP_AGENT_SELF_UPDATE=auto`) un agent
dans un conteneur met à niveau **son propre binaire** : pendant qu'il se vide, il
télécharge `solidping-linux-<arch>.gz` de la version du serveur via le serveur (`GET
/api/v1/agent/releases/<version>/<asset>`, signé avec la clé de
l'agent, redirigé vers la publication GitHub), vérifie son sha256 contre le
`solidping-checksums.txt` de la publication, puis se remplace par lui sans quitter le conteneur.
Le tableau de bord affiche ensuite « self-updated, image vX » à côté de sa version.

| Runtime | `auto` | `true` | `false` |
|---|---|---|---|
| Docker, Podman | auto-mise à niveau | auto-mise à niveau | quitte, la politique de redémarrage le redémarre (même image) |
| Kubernetes | quitte, le kubelet télécharge l'image (`imagePullPolicy: Always`) | auto-mise à niveau | quitte |
| Binaire (pas dans l'image) | épinglé, rien ne se passe | épinglé, rien ne se passe | épinglé, rien ne se passe |

- **Elle ne s'applique jamais** à un agent épinglé (`SP_AGENT_IGNORE_VERSION_DRIFT=true`,
  le défaut pour un binaire) ni à un build de développement.
- **Tout échec retombe sur la sortie** : un téléchargement échoué, une incompatibilité de
  checksum, un `SP_AGENT_UPDATE_DIR` en lecture seule ou `noexec`, un répertoire de mise à jour
  qu'un autre compte peut écrire, une erreur d'exec. L'agent quitte alors avec 0 comme décrit
  ci-dessus. Pointez `SP_AGENT_UPDATE_DIR` vers un répertoire privé, inscriptible et autorisant
  l'exécution si le défaut ne le permet pas.
- **Les redémarrages conservent la nouvelle version** : lorsque le conteneur redémarre, l'agent
  démarre le binaire le plus récent qu'il a téléchargé et qui est plus récent que celui de
  l'image. Un binaire téléchargé qui échoue à atteindre le serveur deux fois de suite est
  supprimé, et l'agent exécute à nouveau le binaire de l'image.
- **L'usage disque est borné** : l'agent conserve le binaire qu'il exécute et le précédent, et
  supprime les autres.
- **Limite connue** : seul le binaire est mis à niveau. Le reste de l'image (ses couches de base,
  ses certificats CA, Chromium pour les contrôles navigateur) reste à l'ancienne jusqu'à ce que le
  conteneur soit recréé. Télécharger l'image (le timer ci-dessus, ou `imagePullPolicy: Always`)
  reste le chemin recommandé ; l'auto-mise à niveau est le filet de sécurité.

Lorsque le serveur a demandé à un agent de se mettre à niveau et qu'il est revenu sur son ancienne
version, le tableau de bord l'indique à côté de sa version, avec le correctif pour son runtime.

### Kubernetes {#kubernetes}

Gardez l'identité dans un Secret et injectez-la comme `SP_AGENT_KEYS`. L'agent n'a alors besoin
d'aucun volume, ce qui est ce que vous voulez dans un cluster : le pod est sans état, de sorte
qu'il peut être replanifié sur n'importe quel nœud, recréé ou reconstruit depuis le manifest sans
jamais perdre ni migrer de stockage.

L'enrôlement se produit **une fois**, dans un Pod jetable, et produit ce Secret.

#### 1. Enrôler {#1-enroll}

Générez un jeton d'enrôlement, mettez-le dans un Secret, et exécutez le Pod ci-dessous. Le
sidecar `extract` partage un `emptyDir` avec l'agent, c'est ainsi que le fichier de clés devient
lisible — le conteneur de l'agent lui-même est distroless et n'a pas de shell.

```yaml
apiVersion: v1
kind: Pod
metadata:
  name: solidping-agent-enroll
spec:
  restartPolicy: Never
  securityContext:
    # distroless :nonroot runs as uid 65532. Without this fsGroup the shared
    # volume stays root-owned and the agent cannot write the 0600 keys file.
    fsGroup: 65532
  containers:
    - name: agent
      image: solidping.example.com/solidping:current
      env:
        - name: SP_NODE_ROLE
          value: agent
        - name: SP_AGENT_SERVER_URL
          value: https://solidping.example.com
        - name: SP_AGENT_ENROLLMENT_TOKEN
          valueFrom:
            secretKeyRef: { name: solidping-agent-enrollment, key: token }
      volumeMounts:
        - name: keys
          mountPath: /data
    - name: extract
      image: alpine:3.22
      command: ["sleep", "900"]
      volumeMounts:
        - name: keys
          mountPath: /data
  volumes:
    - name: keys
      emptyDir: {}
```

```bash
printf '%s' "$TOKEN" | kubectl create secret generic solidping-agent-enrollment \
  --from-file=token=/dev/stdin
kubectl apply -f agent-enroll-pod.yaml
kubectl logs solidping-agent-enroll -c agent | grep "agent enrolled"
```

#### 2. Capturer l'identité {#2-capture-the-identity}

Tuyauterez-la du sidecar directement dans son propre Secret — ne l'échow jamais dans un
terminal ni dans un historique de shell :

```bash
kubectl exec solidping-agent-enroll -c extract \
  -- sh -c "base64 /data/agent-keys.json | tr -d '\n'" \
  | kubectl create secret generic solidping-agent-keys --from-file=keys=/dev/stdin

kubectl delete pod solidping-agent-enroll
kubectl delete secret solidping-agent-enrollment
```

Ce Secret est désormais la **seule** copie de l'identité — sauvegardez-le là où vous
gardez vos secrets. Le perdre signifie révoquer l'agent et en enrôler un nouveau.

#### 3. Exécuter {#3-run}

```yaml
apiVersion: apps/v1
kind: Deployment
metadata:
  name: solidping-agent
spec:
  replicas: 1
  selector:
    matchLabels: { app: solidping-agent }
  template:
    metadata:
      labels: { app: solidping-agent }
    spec:
      securityContext:
        runAsNonRoot: true
      containers:
        - name: agent
          image: solidping.example.com/solidping:current
          # Pull on every restart: the server asks the agent to restart when
          # its version changes, and `current` then resolves to the new one.
          imagePullPolicy: Always
          env:
            - name: SP_NODE_ROLE
              value: agent
            - name: SP_AGENT_SERVER_URL
              value: https://solidping.example.com
            # Pins the worker identity across restarts.
            - name: SP_NODE_NAME
              value: dc1-agent
            # The whole identity — takes precedence over SP_AGENT_KEYS_FILE,
            # so no volume is needed.
            - name: SP_AGENT_KEYS
              valueFrom:
                secretKeyRef: { name: solidping-agent-keys, key: keys }
```

#### Surveiller le cluster lui-même {#monitor-the-cluster-itself}

Un agent qui tourne dans un cluster peut surveiller ses Deployments et les lister pour la
découverte, avec le compte de service de son propre pod et sans identifiant stocké : voir
[Depuis un agent dans le cluster](./check-types.md#kubernetes-in-cluster).

#### Haute disponibilité {#high-availability}

Enrôlez plusieurs agents dans la même localisation — chacun avec **sa propre** identité
(propre Secret) et un jeton d'enrôlement chacun. Ils partagent le travail via le même mécanisme de
bail que les workers cloud — si un agent meurt, ses baux expirent et un frère reprend les
contrôles. Ne pointez jamais deux répliques de pod vers le même Secret de clés : deux agents
présentant la même identité sont indiscernables pour le serveur, donnez donc à chaque réplique la
sienne.

Comme l'agent en fonctionnement ne conserve aucun état local, le Deployment n'a besoin d'aucun
volume, d'aucun `fsGroup`, ni d'aucun `strategy: Recreate` — il peut utiliser la mise à jour
déroulante par défaut et être replanifié sur n'importe quel nœud librement.

## Savoir quand un agent passe hors ligne {#knowing-when-an-agent-goes-offline}

Vous seul pouvez redémarrer un agent qui s'exécute sur votre machine, donc SolidPing vous dit
quand l'un d'eux s'arrête.

- **En ligne / Hors ligne.** La page Private Locations montre chaque agent comme en ligne s'il a
  été vu dans les 5 dernières minutes, et chaque localisation comme en ligne, dégradée
  (certains agents hors ligne), hors ligne ou sans agent.
- **Un moniteur de vivacité par localisation.** Créer une localisation crée aussi un contrôle,
  `Private location: <name>`, qui passe down quand aucun des agents de la localisation n'est
  connecté, et qui avertit quand certains ne le sont pas. Il notifie via votre politique
  d'escalade et vos intégrations comme tout contrôle, peut se trouver sous une fenêtre de
  maintenance pendant une mise à niveau planifiée d'agent, et ne compte pas dans votre quota de
  contrôles.
  Voir [Vivacité d'une localisation privée](./check-types.md#private-location-liveness).
  Vous pouvez le désactiver ou le supprimer ; la page affiche alors **Liveness monitor off**
  avec un bouton pour le réactiver.
- **Événements de connexion.** Chaque connexion et déconnexion d'agent est consignée dans le
  [journal d'audit](./audit-log.md), avec la raison de la déconnexion. Le résultat down du
  moniteur cite la dernière.

## Garder les agents à jour {#keeping-agents-up-to-date}

Les agents à partir de la v0.54 suivent la version du serveur tout seuls (voir
[Garder les agents sur la version du serveur](#keeping-agents-on-the-servers-version)).
Les agents plus anciens ne redémarrent jamais sur demande, et les agents installés depuis un tag
mobile ne bougent pas au redémarrage. SolidPing vous le dit quand cela arrive :

- la page **Private locations** affiche une bannière « Some of your agents are out of
  date » ;
- un événement `agent.outdated` est ajouté aux événements de votre organisation, et vos
  propriétaires et administrateurs reçoivent un e-mail par agent et par version de serveur, dès
  qu'un agent est sur un build plus ancien que le serveur et qu'il soit antérieur aux mises à
  niveau automatiques ou qu'il soit resté en retard pendant 72 heures.

Le correctif est le même partout. Avec Docker, exécutez
`docker compose pull && docker compose up -d`, puis basculez l'image vers
`<your-server-host>/solidping:current` et ajoutez le timer de téléchargement décrit ci-dessus.
Avec Kubernetes, définissez `imagePullPolicy: Always` et l'image à
`<your-server-host>/solidping:current`. Les agents épinglés délibérément
(`SP_AGENT_IGNORE_VERSION_DRIFT=true`) et les agents cloud propres à SolidPing ne sont jamais
signalés.

### Le badge « Outdated » {#the-outdated-badge}

Un agent qui exécute une version antérieure à la **version minimale d'agent** du serveur
(`0.54.0`), ou qui n'a jamais signalé sa version, affiche un badge rouge **Outdated** dans la
table des agents ; son infobulle nomme le minimum. Le badge est indépendant de « Drifted » (un
écart avec la propre version du serveur) et de « Unsupported » (une version que le serveur ne sert
plus intégralement), et se classe entre eux :
Unsupported, puis Outdated, puis Pinned, puis Drifted. Rien n'est refusé : l'agent
continue de fonctionner, et journalise une erreur à chaque connexion indiquant qu'il est en dessous
du minimum.

Une tâche horaire consigne depuis quand chaque agent est obsolète, ajoute un
événement `agent.outdated` par agent et par version minimale, et, dès qu'un agent est obsolète
depuis 24 heures et a été vu dans les 7 derniers jours, envoie à vos propriétaires et
administrateurs un message unique par organisation listant chaque agent de ce type. Pour mettre à
niveau, suivez le correctif ci-dessus : téléchargez la dernière image et redémarrez l'agent, ou
installez le dernier binaire. Les agents cloud propres à SolidPing ne reçoivent que le badge.

## 4. Cibler la localisation depuis un contrôle {#4-target-the-location-from-a-check}

Le sélecteur de région du formulaire de contrôle liste vos localisations privées à côté des
régions cloud (badgées **Private**). Un contrôle peut cibler :

- **uniquement des localisation(s) privée(s)** — ses champs secrets (mots de passe, jetons) sont
  stockés en *sealed-only* : chiffrés pour les agents actifs de la localisation. Le serveur ne
  peut pas les déchiffrer après l'écriture.
- **un mélange de localisations privées et de régions cloud** — les secrets sont stockés deux fois
  : l'enveloppe standard côté serveur pour la distribution cloud *plus* le blob scellé pour vos
  agents.

:::caution Enrôlez d'abord l'agent
Enregistrer des identifiants sur un contrôle qui cible **uniquement** des localisations privées
nécessite au moins un agent actif à cet endroit — l'écriture est sinon rejetée avec une erreur de
validation. Il n'y a pas de repli : stocker les secrets côté serveur « pour le moment » briserait
la garantie sealed-only, et le contrôle ne pourrait de toute façon pas s'exécuter sans un blob que
ses agents peuvent ouvrir. Enrôlez l'agent, puis enregistrez le contrôle.

(Un contrôle **mixte** privé+cloud n'a pas cette restriction : le côté cloud a légitimement besoin
de l'enveloppe côté serveur, il s'enregistre donc normalement et est marqué
*needs re-seal* jusqu'à ce qu'un agent existe.)
:::

### Crawler depuis une localisation privée {#crawl-from-a-private-location}

Un [crawl de site web](./check-types.md#website-crawl) peut cibler une localisation privée : ses
agents récupèrent les pages, de sorte qu'un intranet, un site de staging derrière un VPN ou un
site joignable uniquement depuis votre réseau peut être crawled. La localisation n'a pas besoin
d'agent actif lorsque vous créez le contrôle. Les agents plus anciens que la v0.41 ne peuvent pas
exécuter de crawls : le sélecteur de région désactive une localisation dont les agents ne
signalent aucun support de crawl, avec une invite à les mettre à niveau. Chaque URL récupérée
compte dans votre limite de contrôles par minute, comme depuis une région cloud.

### Scanner le réseau de la localisation {#scan-the-locations-network}

L'agent d'une localisation peut lister les hôtes de votre réseau avec un
[contrôle `lan-scan`](./check-types.md#lan-scan), de sorte que SolidPing les
trouve et leur suggère des contrôles (voir
[Découverte](./discovery.md#lan-listings)). C'est désactivé par défaut :
l'opérateur de l'agent décide de ce qui peut être scanné.

1. Sur l'agent, définissez `SP_AGENT_DISCOVERY_ENABLED=true` et
   `SP_AGENT_DISCOVERY_CIDRS` aux préfixes qu'il peut sonder :

   ```bash
   SP_AGENT_DISCOVERY_ENABLED=true
   SP_AGENT_DISCOVERY_CIDRS=10.0.0.0/8,192.168.0.0/16
   ```

   La liste contient des préfixes IPv4 masqués. Loopback, `0.0.0.0`, les plages link-local et
   multicast sont refusées, et une liste invalide arrête l'agent au démarrage. Redémarrez l'agent :
   la ligne de la localisation dans **Private locations** affiche alors un badge **Discovery**.
2. Ouvrez **Organisation → Découverte → Nouveau contrôle d'inventaire**,
   choisissez **LAN scan**, saisissez les CIDRs (ils doivent être inclus dans
   la liste de l'agent), et exécutez le contrôle depuis la localisation.
3. Examinez les suggestions du contrôle. Les contrôles promus depuis lui
   s'exécutent depuis la localisation.

*Depuis v0.73*, le contrôle est down, avec la raison, sur un agent qui n'a pas
été démarré avec `SP_AGENT_DISCOVERY_ENABLED=true` ou pour une plage hors de
`SP_AGENT_DISCOVERY_CIDRS`, et son listage ne sonde rien. Le serveur ne confie
un listage LAN qu'à un agent qui déclare à la fois les capacités de découverte
et de découverte depuis un contrôle ; un agent antérieur à v0.73 n'est jamais
choisi. L'agent borne chaque page qu'il liste : une tranche de 128 adresses,
au plus 64 sondages concurrents, 1 seconde par sondage, 32 ports et 10
minutes. Les plages hors `SP_AGENT_DISCOVERY_CIDRS` sont refusées quoi que
demande le serveur.

Ajouter la clé `discovery`, ou demander **Découvrir maintenant**, nécessite une
appartenance administrateur à l'organisation et n'est pas disponible pendant
l'impersonnalisation. Voir [Découverte](./discovery.md#lan-listings) pour le
quota quotidien d'adresses SaaS.

### Mettre à jour la configuration d'un contrôle scellé {#updating-a-sealed-checks-configuration}

Les identifiants sealed-only sont invisibles pour le serveur, ce qui façonne le comportement de
`PATCH` :

- **Secrets absents de la requête** — le blob scellé existant est conservé
  **exactement tel quel**. Le serveur ne peut pas le déchiffrer, donc il ne peut pas y fusionner
  un changement partiel ; le laisser intact est la seule option sûre. Les champs non secrets (URL,
  en-têtes, période…) se mettent à jour normalement.
- **Secrets présents dans la requête** — le blob entier est remplacé par un nouveau scellé pour
  les agents actuellement actifs de la localisation.

Il n'y a donc aucun moyen de changer *un* champ secret d'un contrôle sealed-only en laissant les
autres tranquilles : renvoyez tous les secrets dont le contrôle a besoin, ou aucun. (C'est une
propriété du chiffrement, pas une limitation de l'API — il en va de même pour tout magasin en
zero-knowledge.)

### Re-sceller {#re-sealing}

Le blob scellé nomme les agents exacts pour lesquels il a été chiffré, de sorte que les
changements d'appartenance des agents comptent :

- **Un nouvel agent rejoint la localisation** — les contrôles en mode mixte sont re-scellés
  automatiquement. Les contrôles sealed-only ne peuvent pas l'être (le serveur ne peut pas les
  lire) : ils sont marqués **needs re-seal** — comme `needsReseal: true` dans la réponse de détail
  API du contrôle et comme une bannière d'avertissement sur la page du contrôle dans le tableau de
  bord — et le nouvel agent signale une erreur de tâche claire (*"credentials not
  sealed for this agent — re-save the check's credentials"*). Ré-enregistrer les identifiants du
  contrôle corrige le problème.
- **Un agent est révoqué** — il perd l'accès immédiatement (sa connexion active est fermée et les
  reconnexions reçoivent un 403), et les contrôles en mode mixte sont re-scellés sans lui.
  **Avertissement honnête :** un agent révoqué a déjà vu les identifiants qui lui étaient scellés
  pendant qu'il était actif — considérez-les comme exposés et faites-les tourner.

### Faire tourner la clé de scellement d'un agent {#rotating-an-agents-sealing-key}

Chaque agent scelle avec sa propre clé, générée à l'enrôlement. Vous pouvez la remplacer à tout
moment sans réenrôler l'agent :

- **Depuis le tableau de bord** — sous **Organization → Private locations** (ou la page de
  l'agent), utilisez **Rotate key** sur l'agent et confirmez. L'agent doit être connecté et garder
  son identité dans un fichier de clés inscriptible
  (`SP_AGENT_KEYS_FILE`, le défaut). Le bouton est désactivé, avec la raison, pour un agent qui ne
  peut pas tourner tout seul.
- **Depuis la ligne de commande** — pour un agent dont l'identité est épinglée avec
  `SP_AGENT_KEYS` (un Secret Kubernetes, par exemple), exécutez :

  ```bash
  SP_AGENT_KEYS=... solidping agent keys rotate
  # or, for a keys file:
  solidping agent keys rotate --file /data/agent-keys.json
  ```

  Il ajoute une nouvelle clé de scellement au-dessus de l'identité, hors ligne, et affiche la
  nouvelle valeur de `SP_AGENT_KEYS` (ou réécrit le fichier). Stockez-la, redémarrez l'agent : il
  enregistre la nouvelle clé à sa prochaine connexion.

Dans les deux cas, l'agent enregistre la nouvelle clé **avant** de le dire au serveur, puis
prouve qu'il détient à la fois l'ancienne et la nouvelle clé. Le serveur bascule vers la nouvelle
clé et l'agent re-wrape chaque secret scellé qui liste encore l'ancienne (un re-wrap par les
pairs, comme dans [Re-sceller](#re-sealing)). Dans une localisation avec un seul
agent le secret re-wrappé est stocké directement ; avec plusieurs agents un second agent le
confirme. L'agent conserve son ancienne clé tant que rien ne l'utilise plus, puis s'en débarrasse.
Un crash à tout moment est sans danger : l'agent termine la rotation lorsqu'il se reconnecte.
Chaque rotation écrit un événement `agent.sealing_key_rotated`.

**Avertissement honnête :** une rotation re-scelle les secrets stockés ; elle ne protège pas les
copies des anciens blobs scellés que quelqu'un peut déjà détenir. Si vous faites tourner parce
qu'une clé a fui, **changez aussi les identifiants**.

### Clés de scellement post-quantiques {#post-quantum-sealing-keys}

Les secrets scellés étaient adressés à des clés age X25519 classiques. Quelqu'un qui copie des
blobs scellés aujourd'hui (un dump de base de données, une sauvegarde) pourrait les ouvrir le jour
où X25519 sera cassé. Depuis 0.62.0, chaque nouvelle clé est **hybride** : ML-KEM-768 + X25519
(clés publiques `age1pq1…`, 1 959 caractères ; secrets `AGE-SECRET-KEY-PQ-1…`).
0.62.0 est aussi la version minimale d'agent.

- **Les nouveaux agents** génèrent une clé hybride. Le serveur refuse d'enrôler un binaire plus
  ancien qui envoie une clé classique (`SEALING_KEY_CLASSIC`, avec la version à installer). Les
  agents déjà enrôlés continuent de se reconnecter.
- **Les agents existants** avec un fichier de clés inscriptible se convertissent d'eux-mêmes à
  leur prochaine connexion : ils ajoutent une clé hybride et l'enregistrent (un événement
  `agent.sealing_key_rotated` avec déclencheur `conversion`).
- **Les agents dont les clés viennent de `SP_AGENT_KEYS`** ne peuvent pas enregistrer une
  nouvelle clé. Ils journalisent une erreur à chaque démarrage, et le tableau de bord affiche
  **Key update needed**. Exécutez `solidping agent keys rotate` (voir ci-dessus), déployez la
  nouvelle valeur de `SP_AGENT_KEYS` et redémarrez l'agent.

Une localisation avec **une clé par agent** scelle un secret pour des clés d'une seule sorte.
Tant que l'un de ses agents n'a qu'une clé classique, la localisation reste classique : la clé
hybride d'un agent converti attend, affichée comme **Waiting for the switch**. La première clé
hybride ouvre une **fenêtre de 30 jours**. La localisation bascule vers les clés hybrides dès que
chaque agent en a une, ou à la fin des 30 jours si au moins un agent s'est converti. Lors de la
bascule, les agents convertis re-wrappent chaque secret scellé pour les clés hybrides. Un agent
sans clé hybride à ce moment est **out of sync** : il continue d'exécuter les secrets qui listent
encore son ancienne clé, n'en reçoit pas de nouveaux, et rattrape dès qu'il enregistre une clé
hybride. Les administrateurs de l'organisation reçoivent un e-mail 24 heures après l'ouverture de
la fenêtre, 7 jours avant la bascule, et à la bascule si un agent est out of sync. La bascule
écrit un événement `private_region.sealing_switched`, et chaque agent out of sync un
`agent.out_of_sync`.

Une localisation avec **une clé de région partagée** n'a pas de fenêtre : remplacez la clé par une
nouvelle (tableau de bord, ou `solidping agent region-key generate`, qui affiche des clés
hybrides). Le tableau de bord affiche **Region key in the old format** pour une clé classique.
Distribuez d'abord la nouvelle clé aux agents : lorsqu'un agent actif de la localisation ne
signale pas la détenir, le serveur répond `409
REGION_KEY_NOT_DISTRIBUTED` avec la liste, et le tableau de bord demande confirmation avant de la
définir malgré tout (`force`). Les agents détenant l'ancienne clé re-wrappent ensuite les secrets
scellés pour elle.

**Avertissement honnête :** le re-scellement pour les clés post-quantiques protège les secrets à
partir de maintenant. Il ne protège pas les copies des anciens blobs classiques que quelqu'un peut
déjà détenir : une fois la conversion faite, **changez les identifiants** si une telle copie peut
exister.

## Modèle de sécurité {#security-model}

| Propriété | Mécanisme |
|---|---|
| L'agent ne peut pas lire les données de l'organisation | Le protocole n'est que réclamation/résultat (contrôles, et découverte et crawl opt-in) ; garanti côté serveur |
| L'agent ne peut pas réclamer du travail étranger | Les réclamations sont strictement limitées à l'organisation **et** à la région exacte de l'agent |
| Aucun identifiant d'agent volable | Authentification par signature Ed25519 ; la base de données ne stocke que des clés publiques |
| L'enrôlement ne peut pas être rejoué | Jeton à usage unique, consommation atomique, hachage seul au repos |
| Le serveur ne peut pas lire les secrets sealed-only | Chiffrement age multi-destinataires pour les clés d'agent (hybride ML-KEM-768 + X25519) |
| Un agent emballé ne peut pas inonder | Droit de taux de contrôles par organisation garanti lors de la distribution |

### Limitations connues {#known-limitations}

Dites simplement, parce que les avertissements d'une fonctionnalité de sécurité comptent plus que
son marketing :

- **La protection contre le rejeu des reconnexions est par instance.** Chaque reconnexion d'agent
  est signée sur `method|requestURI|timestamp|nonce|sha256(body)`, et le serveur se souvient des
  nonces récents
  pour rejeter les rejeux. Cette mémoire est **locale à l'instance du serveur qui a traité la
  connexion**. Si vous exécutez SolidPing en plusieurs répliques derrière un répartiteur de charge,
  un attaquant qui capture un handshake signé pourrait le rejouer contre une *autre* réplique dans
  la fenêtre de dérive de ±5 minutes et ouvrir une connexion en tant que cet agent. Les gardes
  restants tiennent toujours — la connexion reste limitée à l'organisation et à la région de cet
  agent, ne peut toujours que réclamer/soumettre des contrôles, et ne peut déchiffrer aucun
  identifiant sans la clé privée X25519 de l'agent, qui ne quitte jamais l'agent. Les déploiements
  mono-instance ne sont pas affectés.
  Un magasin de nonces partagé (p. ex. adossé à Redis/Postgres) fermerait l'écart multi-répliques ;
  d'ici là, préférez terminer les connexions d'agents sur une seule réplique si cela fait partie de
  votre modèle de menace.
- **Les indices `jobs-available` sont par instance également.** Un agent connecté à la réplique
  A n'est sollicité que par les événements de création de contrôles observés sur la réplique A.
  C'est une optimisation de latence, pas un mécanisme de correction : le sondage de réclamation
  régulier de l'agent reprend le travail quoi qu'il en soit.
- **La révocation n'est pas rétroactive.** Voir l'avertissement de rotation ci-dessus — révoquer
  un agent l'empêche de recevoir du travail *nouveau* et des identifiants *futurs*, mais tout ce
  qu'il a déjà déchiffré lui est déjà connu.
- **Les listages et les crawls utilisent les routes de tâches génériques de l'agent.** Un listage
  (et un crawl) est réclamé via `/api/v1/agent/tasks/*`, avec la même limitation
  organisation-et-région-exacte que les réclamations de contrôles.
- **Un listage sur un socket local suit l'agent qui l'exécute.** Un contrôle
  avec la [découverte depuis un contrôle](./discovery.md#from-a-check) activée
  liste avec l'agent qui prend le listage, qui doit avoir la capacité
  `check-discovery` (`SP_AGENT_CHECK_DISCOVERY_ENABLED`, activée par défaut).
  Un contrôle `docker` sur un socket local, dans une localisation à deux
  agents, liste les deux hôtes tour à tour. Donnez à un tel contrôle une
  localisation à un seul agent.
  La section Découverte du formulaire d'un contrôle le dit aussi : pour une
  localisation dont aucun agent ne déclare la capacité, elle prévient que le
  contrôle n'y fera pas d'inventaire tant qu'un agent n'est pas mis à jour ou
  autorisé (*depuis v0.73*).
- **La liste d'autorisation ne borne que la découverte.** `SP_AGENT_DISCOVERY_CIDRS` limite ce
  qu'un listage LAN peut sonder. Les contrôles et les requêtes de trace peuvent déjà atteindre tout
  hôte vers lequel l'agent route, de sorte que le filtrage réseau de l'hôte de l'agent est la vraie
  frontière.
- **Le DNS inverse passe par le résolveur de l'agent.** Les noms des hôtes actifs sont résolus par
  l'agent, pas par le serveur.
- **ICMP nécessite un privilège.** Les sondes de vivacité nécessitent `NET_RAW` ou la sysctl
  `net.ipv4.ping_group_range`. Sans eux, un listage LAN retombe sur une vivacité TCP uniquement, et les
  hôtes qui ne répondent qu'à ICMP sont manqués.
- **Les réclamations de tâches partagent la fenêtre de rejeu du handshake.** La fenêtre de rejeu
  par réplique décrite ci-dessus s'applique aussi aux réclamations de tâches.
