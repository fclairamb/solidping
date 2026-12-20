---
sidebar_position: 5.5
title: Politique d'egress
---

# Politique d'egress

Un contrôle se connecte à une cible choisie par quelqu'un de l'organisation.
Sur une instance auto-hébergée, surveiller votre réseau interne est le but
même. Sur un déploiement partagé multi-locataires, ce ne l'est pas : un
contrôle visant `http://169.254.169.254/latest/meta-data/` ou
`http://localhost:4000/` lirait les identifiants cloud du worker lui-même ou
son API interne, et les ramènerait dans ses résultats.

La politique d'egress décide si les workers de contrôle d'un processus peuvent
se connecter à des **adresses non publiques**.

## Défauts {#defaults}

| Où le contrôle s'exécute | Cibles privées |
|---|---|
| Auto-hébergé (`SP_DEPLOYMENT_MODE=self-hosted`, le défaut) | Autorisées |
| Workers partagés SaaS (`SP_DEPLOYMENT_MODE=saas`) | **Refusées** |
| [Agent de localisation privée](/features/private-locations) (`SP_NODE_ROLE=agent`) | Autorisées |

La politique est évaluée dans le processus qui établit la connexion, à partir
de sa propre configuration. Un contrôle placé sur une localisation privée
s'exécute sur votre agent et peut atteindre votre réseau. Le même contrôle
placé sur une région SaaS partagée s'exécute sur un worker partagé et est
refusé.

## Configuration {#configuration}

| Variable | Paramètre système | Défaut | Description |
|---|---|---|---|
| `SP_EGRESS_ALLOW_PRIVATE` | `egress.allow_private_targets` | dérivé (voir ci-dessus) | `true` permet aux workers de contrôle de ce processus d'atteindre des adresses non publiques, `false` les leur refuse. Non défini ou vide conserve le défaut dérivé |

La variable d'environnement l'emporte sur le paramètre système. Le paramètre
est lu au démarrage, donc redémarrez les workers après l'avoir changé. Les
agents n'ont pas de base de données et ne lisent que la variable
d'environnement.

## Ce qui est refusé {#what-is-refused}

Une cible est refusée quand elle **résout** vers l'une de ces plages :

| Plage | Ce que c'est |
|---|---|
| `127.0.0.0/8`, `::1` | Boucle locale |
| `10.0.0.0/8`, `172.16.0.0/12`, `192.168.0.0/16` | Réseaux privés RFC 1918 |
| `100.64.0.0/10` | NAT de classe opérateur, utilisé comme espace interne par certains clouds |
| `169.254.0.0/16` | Link-local, y compris l'endpoint de métadonnées cloud `169.254.169.254` |
| `fc00::/7` | Adresses IPv6 uniques locales |
| `fe80::/10`, `fec0::/10` | IPv6 link-local et site-local obsolète |
| `0.0.0.0/8`, `::/96` | « Ce réseau », l'adresse non spécifiée et l'IPv4-compatible IPv6 obsolète (`::a.b.c.d`) |
| `192.0.0.0/24`, `198.18.0.0/15`, `100::/64` | Assignations de protocole, benchmarking, discard |
| `224.0.0.0/4`, `ff00::/8`, `240.0.0.0/4` | Multicast, réservé et broadcast |

Les adresses IPv4-mappées IPv6 (`::ffff:10.0.0.1`), les adresses NAT64
(`64:ff9b::/96`) et les adresses 6to4 (`2002::/16`) sont jugées d'après
l'adresse IPv4 qu'elles portent.

## Fonctionnement {#how-it-works}

Le contrôle est gardé là où la connexion est établie, pas sur la chaîne d'URL :

1. Le nom d'hôte est résolu **une fois**.
2. Chaque réponse non publique est abandonnée. S'il ne reste rien de public,
   le contrôle est refusé.
3. La connexion va vers l'IP qui vient d'être vérifiée, jamais de nouveau vers
   le nom d'hôte. Une réponse DNS qui change entre le contrôle et la connexion
   (DNS rebinding) ne peut pas passer.
4. Le socket revérifie l'adresse à laquelle il se connecte réellement, en
   dernière ligne de défense.

Les redirections, les connexions supplémentaires (mode passif FTP, brokers
Kafka annoncés par le cluster, drivers de bases de données) et les contrôles
JavaScript (`http`, `tcp`, `udp`, websockets, sous-contrôles) passent tous par
le même garde.

Un contrôle refusé rapporte **Erreur** (pas En panne) avec ce message :

```
target resolves to a non-public address, denied by egress policy: internal.acme.com;
an operator can allow private targets on this worker with SP_EGRESS_ALLOW_PRIVATE=true
(system parameter egress.allow_private_targets)
```

Le message nomme l'hôte que vous avez configuré, jamais l'adresse vers
laquelle il a résolu : sur un worker partagé, cette adresse vient du DNS
interne du worker. L'adresse résolue n'est écrite que dans le journal du
serveur.

Le résultat porte aussi `egress_denied: true`. Aucun traçage de chemin n'est
jamais lancé vers une adresse refusée.

## Par type de contrôle {#per-check-type}

| Types de contrôles | Gardés |
|---|---|
| http, prometheus, websocket, tcp, ssl, udp, grpc, ssh, sftp, ftp, smtp, imap, pop3, rdp, sip, ntp, snmp, a2s, minecraft, icmp | L'hôte cible |
| postgresql, mysql, mssql, oracle, mongodb, redis, clickhouse, kafka, rabbitmq (API de management incluse), mqtt | Chaque connexion ouverte par le driver |
| js | Chaque appel `http`, socket et websocket, et chaque sous-contrôle |
| dns, dnsbl | Un `nameserver` personnalisé. Le résolveur système du worker n'est pas une cible et n'est pas gardé |
| freebox_line, kubernetes | L'URL de base de la box, le serveur d'API du cluster |
| browser, js `browser.open()` | Chaque connexion que Chrome établit, WebSockets compris, via un proxy gardé ; l'URL naviguée avant que Chrome ne la charge (voir les limites) |
| Tout contrôle avec un [tunnel](/features/tunnels) | Le premier saut seulement (le bastion SSH ou le proxy SOCKS5 contacté depuis le worker). Ce qu'il atteint — la cible, ou les sauts suivants d'une chaîne — est son propre réseau, pas celui du worker |
| domain | Non gardé : il interroge les serveurs RDAP et WHOIS des registres, pas un hôte que vous choisissez |
| heartbeat, email, private_location | Non gardés : passifs, ils n'établissent aucune connexion sortante |

### Proxy HTTP sortant {#outbound-http-proxy}

Une politique stricte ignore `HTTP_PROXY` / `HTTPS_PROXY` pour les contrôles :
un proxy cacherait l'adresse de destination au garde. SolidPing journalise un
avertissement au démarrage quand elles sont définies et ignorées. Sous une
politique permissive, les contrôles les traversent ; voir
[Proxy HTTP sortant](/configuration/outbound-proxy). Le proxy d'egress gardé du
navigateur n'est jamais chaîné à un proxy d'environnement.

## Expéditeurs de notifications {#notification-senders}

L'URL d'une intégration de notification est choisie de la même façon que la
cible d'un contrôle — par un membre de l'organisation — donc elle est couverte
par la même politique, évaluée depuis la même configuration
`SP_EGRESS_ALLOW_PRIVATE` / `egress.allow_private_targets`. La différence est
l'*endroit* où cela s'exécute : les livraisons de notifications se produisent
dans le processus API ou jobs, pas sur un worker de contrôle, donc la politique
y est construite et appliquée à la place.

| Canal | Champ gardé |
|---|---|
| webhook | `url` |
| gotify | `server_url` |
| waha | `server_url` |
| mqtt | `broker_url` |
| ntfy | `serverUrl` |
| matrix | `homeserverUrl` |
| Google Chat | `webhook_url` |
| Mattermost | `webhook_url` |
| Webhook de page de statut / abonné Slack | l'URL de livraison |
| webhook (fan-out de publication de page de statut) | `url`, à chaque changement de publication |

Deux vérifications, pour la même raison qu'un contrôle navigateur obtient une
seconde vérification des redirections (voir les limites plus bas) :

1. **À l'enregistrement** (création ou mise à jour de l'intégration), l'URL
   est analysée comme un navigateur lit un hôte — y compris les orthographes
   IPv4 héritées (`2130706433`, `0x7f000001`, `127.1`) — et, sous une politique
   stricte, résolue et rejetée si rien de public n'en sort. C'est ce qui
   transforme une mauvaise URL en une `VALIDATION_ERROR` immédiate au lieu
   d'un échec silencieux au premier déclenchement d'incident.
2. **À la livraison**, l'expéditeur passe par le même transport gardé qu'un
   worker de contrôle : l'hôte est résolu une fois, les réponses non publiques
   sont abandonnées, et la connexion va vers l'adresse épinglée qui vient
   d'être vérifiée — jamais de nouveau vers le nom d'hôte, si bien qu'un DNS
   rebinding entre les deux vérifications ci-dessus ne peut pas passer. Cela
   attrape aussi une ligne enregistrée avant que cette validation n'existe, ou
   pendant que la politique autorisait les cibles privées avant d'être durcie.

Les redirections sont suivies, et chaque saut passe par le même transport gardé,
de sorte qu'un récepteur public répondant `307` vers une adresse interne
n'aille pas plus loin que le premier saut.

Une livraison d'abonné de page de statut refusée compte comme une livraison
échouée : après cinq d'affilée, l'abonnement est désactivé et l'événement
d'audit nomme le refus. Un job de webhook de publication refusé échoue
immédiatement, sans tentatives.

Une livraison refusée échoue avec le même marqueur `egress_denied` et le même
message d'opérateur qu'un contrôle refusé, et — pour un
`POST /orgs/:org/integrations/:uid/test` manuel — la cible ne reçoit aucune
requête du tout.

Les livraisons par bot Slack, Discord et Microsoft Teams, Telegram, PagerDuty,
Pushover et Twilio font toutes un POST vers un hôte fixe du fournisseur choisi
par SolidPing, pas un hôte fourni par un membre d'organisation, donc aucune
d'entre elles ne passe par cette vérification.

## Limites {#limits}

### Contrôles navigateur {#browser-checks}

Chrome a sa propre pile réseau et son propre résolveur, on ne peut donc pas lui
confier le garde. Sous une politique stricte, un contrôle navigateur (ou un
`browser.open()` d'un script) reçoit ces couches à la place :

1. **Chaque connexion passe par le garde.** Chaque session de navigateur
   démarre son propre proxy sur la boucle locale du worker et Chrome reçoit
   l'ordre d'envoyer tout son trafic par lui, localhost compris : le document
   principal, les sous-ressources, les appels `fetch`/XHR, les redirections et
   les WebSockets. Le proxy résout et connecte avec le garde, donc une
   destination non publique est refusée **avant d'être contactée**. Le contrôle
   échoue ensuite avec l'erreur d'egress.
2. **Avant de naviguer**, l'URL est lue comme Chrome la lit. Seules les URL
   `http`/`https` avec un hôte sont acceptées (`http:127.0.0.1/` est refusé).
   Les orthographes IPv4 héritées (`2130706433`, `0x7f000001`, `0177.0.0.1`,
   `127.1`) sont jugées comme l'adresse qu'elles désignent. Un hôte qui résout
   vers une adresse non publique est refusé, et il en va de même pour un hôte
   qui ne résout pas du tout.
3. **Le résolveur de Chrome refuse par défaut** quand SolidPing lance Chrome
   lui-même (pas de `SP_CHECKERS_BROWSER_CDP_URL`) : seul l'hôte navigué est
   mappé vers l'adresse approuvée par la pré-vérification, tout autre nom
   échoue à résoudre. Ce qui ne passerait pas par le proxy ne peut atteindre un
   hôte par son nom.
4. **Pendant le chargement de la page**, l'adresse à laquelle Chrome s'est
   réellement connecté est vérifiée pour chaque réponse et redirection, ainsi
   que l'hôte de chaque WebSocket que la page ouvre. La première non publique
   fait échouer le contrôle avec l'erreur d'egress. Rien de ce qui est lu sur
   la page après cela (titre, texte, `evaluate`, capture d'écran) n'atteint le
   résultat.
5. **WebRTC est désactivé.** Son trafic ne passe pas par un proxy HTTP (ICE
   envoie l'UDP directement vers les adresses qu'une page nomme), donc la page
   vérifiée et ses iframes perdent `RTCPeerConnection` avant que leurs propres
   scripts ne s'exécutent. Un Chrome lancé par SolidPing s'exécute aussi avec
   une politique WebRTC qui interdit l'UDP hors du proxy.
6. **Pas de popups.** Un contrôle n'a jamais besoin d'un second onglet, et un
   popup est une page à part que les couches 4 et 5 n'atteignent pas.
   `window.open` renvoie `null`. Un popup ouvert autrement (un lien
   `target="_blank"`, un formulaire) est fermé dès que Chrome le crée, et le
   contrôle échoue avec « the page opened a new window or tab ». Un contrôle
   navigateur ou JS qui cliquerait un tel lien doit naviguer vers son URL à la
   place.

Un Chrome distant **doit** être lancé avec les drapeaux de politique WebRTC,
comme le font les exemples [Kubernetes](/installation/kubernetes#browser-checks-headless-chrome-sidecar)
et [Docker Compose](/installation/docker-compose#browser-checks-headless-chrome) :
`--force-webrtc-ip-handling-policy=disable_non_proxied_udp` (headless-shell) et
`--webrtc-ip-handling-policy=disable_non_proxied_udp` (Chrome desktop). Ils ne
sont pas facultatifs : sans eux, le confinement WebRTC repose sur le seul
script de SolidPing, et une page qui s'exécute avant que le script ne
l'atteigne (un popup fermé un instant trop tard) peut encore envoyer de l'UDP
vers une adresse interne. Un sidecar déployé avant que ces drapeaux ne soient
documentés a besoin d'une mise à jour de son manifeste.

Le proxy (couche 1) exige que Chrome atteigne la boucle locale du worker. C'est
le cas quand SolidPing lance Chrome lui-même, et pour un Chrome distant dont
`SP_CHECKERS_BROWSER_CDP_URL` est sur la boucle locale (`127.0.0.1`, `::1` ou
`localhost`), comme le [sidecar Kubernetes](/installation/kubernetes#browser-checks-headless-chrome-sidecar).
Un Chrome distant sur une autre machine (un service Docker Compose séparé,
atteint comme `ws://browser:9222`) ne peut pas l'atteindre. Il ne reçoit que
les couches 2 et 4, avec ces limites :

- **La requête elle-même.** La couche 4 voit une réponse après qu'elle est
  arrivée, donc une requête vers une adresse privée (une redirection, une
  sous-ressource, une réponse DNS rebinding) a déjà été envoyée. Son contenu
  n'atteint jamais le résultat.
- **Les requêtes sans réponse** (connexion refusée, timeouts) ne sont pas vues.
  Leur timing peut encore révéler si une adresse interne répond.
- **Un WebSocket** vers un hôte privé fait échouer le contrôle, mais le
  JavaScript de la page a peut-être déjà lu ses trames et les a envoyées à
  l'origine de la page.

Pour obtenir le proxy avec Docker Compose, exécutez le navigateur dans
l'espace de noms réseau de SolidPing (`network_mode: "service:solidping"`) et
pointez `SP_CHECKERS_BROWSER_CDP_URL` vers `ws://127.0.0.1:9222`.

### Hors des workers de contrôle {#outside-the-check-workers}

La politique couvre les contrôles exécutés par les workers. Les expéditeurs de
notifications (voir plus haut) sont gardés aussi, depuis la même configuration,
même s'ils s'exécutent dans le processus API/jobs plutôt que sur un worker.
Quelques autres appels concernant les mêmes types de cibles ne le sont
pourtant pas :

- Les appels d'appairage Freebox faits quand vous connectez une box.

L'endpoint d'outils publics (`POST /api/v1/tools/run`, désactivé sauf si
`SP_TOOLS_ENABLED=true`) ne suit pas cette politique : il refuse toujours les
cibles non publiques, même avec `SP_EGRESS_ALLOW_PRIVATE=true`, et refuse aussi
un nom quand l'une de ses adresses est non publique. Sa recherche DNS
interroge un résolveur public (1.1.1.1, puis 8.8.8.8), jamais le résolveur
système, et refuse les noms internes (`.local`, `.internal`, `.cluster.local`,
labels uniques...).

### Découverte {#discovery}

Sur le serveur, la [découverte réseau](../features/discovery.md) suit la même
politique :

- **Les listages LAN sont refusés sur le serveur** dès que la politique refuse
  les cibles privées (SaaS par défaut, ou `SP_EGRESS_ALLOW_PRIVATE=false`). Un
  [contrôle `lan-scan`](../features/check-types.md#lan-scan) exécuté par le
  serveur est alors down avec la raison (`egress_refused`), et son listage ne
  sonde rien. Un listage LAN public uniquement ne ferait que transformer le
  serveur en scanner de ports Internet. Un contrôle `lan-scan` peut néanmoins
  s'exécuter depuis une
  [localisation privée](../features/private-locations.md#scan-the-locations-network) :
  son agent scanne son propre réseau, borné par la liste d'autorisation propre
  à l'agent. Sous une politique stricte, une localisation privée est le seul
  moyen de lister un LAN.
- **Chaque adresse sondée est vérifiée** avant tout echo ICMP, connexion TCP ou
  recherche DNS inverse, et les connexions TCP passent par la politique. Pour
  un listage Freebox, cela signifie que les hôtes que la box rapporte ne
  sont pas sondés depuis un serveur partagé : ils restent listés à partir des
  données propres de la box, avec une suggestion de ping quand la box les voit
  comme joignables.
- **Les listages de conteneurs** suivent le contrôle `docker` : ils sont
  refusés partout où les contrôles docker le sont (SaaS, sauf sur un nœud agent). Ailleurs, quand la politique refuse les
  cibles privées, un socket `unix://` est refusé et un endpoint `tcp://` est
  contacté via la politique.
- Les listages **Kubernetes** et le test de connexion contactent le serveur
  d'API via la politique, avec le proxy d'environnement (et tout `proxy-url` de
  kubeconfig) désactivés. Un serveur d'API refusé rapporte le message de la
  politique, nommant l'hôte mais pas l'adresse vers laquelle il a résolu. Sur
  SaaS, cela refuse aussi les connexions `inCluster`, dont le serveur d'API est
  une adresse de service privée.

Ces points sont suivis séparément.

#### Le contrat propre à l'appairage Freebox {#freebox-pairings-own-contract}

L'appairage Freebox atteint intentionnellement le réseau propre du membre — une
adresse LAN domestique ou `mafreebox.freebox.fr` est le cas normal, pas quelque
chose à garder — donc il est exempté de la politique ci-dessus par conception,
pas par oubli. Il applique néanmoins son propre contrat d'URL à l'override
`baseUrl` : `https://`, ou `http://` uniquement pour une IP de plage privée ou
un hôte `*.freebox.fr` ; pas de userinfo ; un port de 80, 443 ou 8443. Une URL
hors de ce contrat est rejetée comme `VALIDATION_ERROR` avant toute requête.
Sur un déploiement SaaS, l'override est entièrement désactivé — l'appairage ne
cible jamais que le défaut documenté, `http://mafreebox.freebox.fr` — puisque
un worker partagé n'est jamais le réseau propre du membre. Les déploiements
auto-hébergés ne sont pas concernés.

### Périmètre {#scope}

La politique est par processus. Un opérateur SaaS qui a besoin qu'un worker
partagé atteigne une adresse privée devrait exécuter ce contrôle depuis un
agent de localisation privée plutôt que d'ouvrir le worker entier.
