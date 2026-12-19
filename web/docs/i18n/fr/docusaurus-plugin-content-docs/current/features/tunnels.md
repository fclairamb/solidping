---
sidebar_position: 12
title: Tunnels
---

# Tunnels

Sondez des services joignables uniquement par une **machine bastion** ou un **proxy
SOCKS5** — réseaux privés, services internes à un VPC, base de données derrière une jump box
— sans rien déployer de nouveau. Si vous faites déjà tourner SSH ou un proxy SOCKS, vous avez
déjà tout ce qu'il faut.

Un contrôle capable de tunnel porte une référence (`tunnelCheckUid`) vers un **contrôle
tunnel** de la même organisation : un [contrôle `ssh`](./check-types.md#ssh) (un bastion) ou
un [contrôle `socks5`](./check-types.md#socks5) (un proxy). À chaque exécution, le worker
ouvre une route fraîche à travers lui et appelle la cible du contrôle via cette route. Un
contrôle tunnel peut lui-même être tunnelé, ce qui construit une
[chaîne](#chained-tunnels).

```mermaid
flowchart LR
    Worker["Worker"] -->|SSH| Bastion["Bastion<br/>(ssh check)"]
    Bastion --> Target["internal-api.private:8080"]
```

Cette page s'appelait autrefois *SSH tunnels* (`https://docs.solidping.io/features/ssh-tunnels`) ; l'option
« Run through SSH tunnel » du tableau de bord s'appelle désormais **Run through a tunnel**.
La clé de configuration, `tunnelCheckUid`, n'a pas changé.

## Quand utiliser ceci plutôt qu'un emplacement privé {#when-to-use-this-vs-a-private-location}

Les deux atteignent des choses que les workers cloud ne peuvent pas :

| | Tunnel | [Emplacement privé / agent](./private-locations.md) |
|---|---|---|
| Installation | Pointer vers un contrôle ssh ou socks5 existant | Déployer et enrôler un agent |
| Nécessite un accès entrant | Oui — le port SSH du bastion ou le port du proxy | Non — l'agent appelle vers l'extérieur |
| Protocoles | Tout contrôle basé sur TCP (bases de données, brokers, `http`, `tcp`, …) | Tous les types de contrôle, y compris ICMP/UDP |

Prenez le tunnel quand un bastion ou un proxy existe déjà ; prenez un agent quand rien n'est
joignable depuis l'extérieur.

## Mettre un tunnel en place {#setting-one-up}

1. **Créez le contrôle tunnel.**
   - Pour un bastion SSH : un contrôle `ssh` avec un `username` plus un `password` ou une
     `private_key`, et — requis — son `expected_fingerprint`.
   - Pour un proxy SOCKS5 : un contrôle `socks5` avec son `host`, son `port` (défaut
     `1080`) et, quand le proxy le demande, un `username` et un `password`.
2. **Sur le contrôle que vous voulez tunnelé**, ouvrez **Advanced → Run through a
   tunnel** et choisissez le contrôle tunnel. La liste montre les contrôles ssh et socks5,
   chacun avec son type.

Le bastion ou le proxy est maintenant surveillé pour lui-même, et il est l'unique foyer de
ses identifiants : ils sont stockés chiffrés au repos sur ce seul contrôle, et il n'y a pas
de ressource tunnel séparée à garder synchronisée.

## Proxies SOCKS5 {#socks5-proxies}

Un contrôle `socks5` surveille le proxy (connexion, salutation, authentification
utilisateur/mot de passe, et facultativement un `CONNECT` vers un `testTarget` ; voir
[le type de contrôle](./check-types.md#socks5)) et est utilisable comme tunnel :

- Chaque connexion de la sonde tunnelée est son propre `CONNECT` à travers le proxy. Le
  worker se connecte et s'authentifie quand même une fois au montage du tunnel, si bien qu'un
  proxy en panne ou qui refuse les identifiants est un **échec de tunnel**, pas la cible
  tombée.
- Les noms d'hôte sont envoyés au proxy **non résolus** : c'est le proxy qui les résout,
  comme le fait un bastion.
- Un `CONNECT` que le proxy refuse parce que la cible est injoignable ou a refusé la
  connexion (codes de réponse SOCKS 3, 4, 5, 6) est la **cible** tombée. Tout autre refus
  (non autorisé par le jeu de règles, échec général) est un échec de **tunnel**.
- Il n'y a pas d'équivalent de clé d'hôte : la règle du `expected_fingerprint` ne s'applique
  qu'aux sauts ssh. Préférez un proxy sur un réseau auquel vous faites confiance.

## Tunnels chaînés {#chained-tunnels}

Un contrôle tunnel peut lui-même porter un `tunnelCheckUid` : un contrôle `smtp` peut passer
par un bastion ssh, atteint par un proxy socks5, lui-même atteint par un autre bastion ssh.
Le worker parcourt les références du contrôle vers l'extérieur, puis appelle la route du
saut le plus extérieur vers l'intérieur :

```mermaid
flowchart LR
    Worker["Worker"] -->|hop 1, egress policy| B1["ssh check<br/>edge-bastion"]
    B1 -->|hop 2| P["socks5 check<br/>dc-proxy"]
    P -->|hop 3| B2["ssh check<br/>db-bastion"]
    B2 --> Target["mail.internal:25"]
```

- **Au plus 4 sauts.** Une route plus longue est refusée à l'enregistrement du contrôle
  (sur le champ tunnel) et encore à l'exécution.
- **Pas de boucles.** Une route qui revient à un contrôle déjà sur elle, ou au contrôle
  enregistré, est refusée, en nommant les contrôles concernés.
- **La politique d'egress ne s'applique qu'au saut 1.** Le saut 1 est appelé depuis le
  worker, à travers sa [politique d'egress](../configuration/egress-policy.md). Chaque saut
  suivant est appelé à travers le précédent : il démarre sur le réseau du saut précédent,
  où la politique du worker n'a aucun sens, et son nom d'hôte y est résolu.
- **Minutage.** `tunnel_setup_ms` couvre la mise en place de toute la chaîne ; il reste hors
  du temps de réponse du contrôle. Chaque connexion que la sonde ouvre traverse tous les
  sauts, si bien que le temps de réponse inclut lui-même la latence que les sauts ajoutent.
- **Sortie.** Un résultat chaîné porte `tunnel_hops` (le nombre de sauts). Un saut en échec
  est nommé : `tunnel failed: hop 2 of 3 (socks5 check <uid>): …`, plus
  `tunnel_failed_hop` (sa position, 1 étant le saut appelé depuis le worker),
  `tunnel_failed_check_uid` et `tunnel_failed_check_type`. La sortie d'un tunnel simple est
  inchangée.
- Les sauts sont fermés en ordre inverse (le plus intérieur d'abord) quand l'exécution se
  termine.
- Un contrôle `ssh` lui-même tunnelé est contrôlé **à travers** son tunnel : sa propre sonde
  atteint le serveur de la même façon que la chaîne.

## Types de contrôle pris en charge {#supported-check-types}

Tout type de contrôle basé sur TCP peut passer par un tunnel — les cas d'usage classiques du
bastion (une base de données ou un broker de messages sur un réseau privé) sont tous couverts :

- **Web & réseau :** `http`, `tcp`, `ssl`, `websocket`, `grpc`
- **Bases de données :** `postgresql`, `mysql`, `mssql`, `oracle`, `clickhouse`, `redis`, `mongodb`
- **Brokers de messages :** `rabbitmq`, `kafka`, `mqtt`
- **Courrier :** `smtp`, `imap`, `pop3`
- **Transfert de fichiers :** `ftp`
- **Les contrôles tunnel eux-mêmes :** `ssh`, `socks5` (une [chaîne](#chained-tunnels))

Le sélecteur du tableau de bord n'apparaît que sur les types qui le prennent en charge (l'API
le rapporte comme `supportsTunnel` sur `/api/v1/orgs/{org}/check-types`), si bien que
l'option apparaît automatiquement partout où elle s'applique.

Les types basés sur UDP et ICMP (`icmp`, `udp`, `ntp`, `snmp`, `dns`, `dnsbl`, `sip`,
`a2s`) ne peuvent pas être tunnelés : un transfert SSH `direct-tcpip` et un `CONNECT` SOCKS5
portent **du TCP uniquement**. Pour
ceux-là, utilisez plutôt un [emplacement privé / agent](./private-locations.md).

Pour la même raison, un contrôle `http` avec `httpVersion: "3"` ne peut pas être tunnelé :
HTTP/3 tourne sur QUIC, qui est de l'UDP. HTTP/1.1 et HTTP/2 se tunnelent normalement.

:::note FTP en mode passif
Pour `ftp`, la connexion de contrôle comme les connexions de données en mode passif (PASV)
sont appelées à travers le bastion. Une réserve : un contrôle FTPS **implicit-TLS** tunnelé
se connecte en clair à travers le tunnel — utilisez TLS explicite (`AUTH TLS`) si vous avez
besoin que le canal de contrôle soit chiffré de bout en bout.
:::

- **Scripting :** `js`

:::note Contrôles JavaScript
Les scripts `js` reçoivent trois règles quand le contrôle est tunnelé :

- `http.*`, `http.session()`, et les handles `tcp`/`udp`/`websocket` de
  [`javascript-checks.md`](./javascript-checks.md) sont appelés à travers le tunnel, comme
  tout autre type tunnelé (`udp.open()` reste refusé — l'UDP ne peut pas être tunnelé,
  tunnelé ou non).
- Un sous-contrôle d'un type **absent** du tableau ci-dessus (`solidping.udp(...)`,
  `solidping.icmp(...)`, `solidping.dns(...)`, …) est **refusé** plutôt que d'être
  exécuté en silence depuis le propre réseau du worker — un script ne doit pas pouvoir
  croire qu'il a sondé à travers le bastion quand ce n'était pas le cas.
- `browser.open()` est **refusé** : Chrome a sa propre pile réseau et ne peut pas être
  routé à travers le tunnel (il n'a pas non plus d'authentification SOCKS).

Voir [Contrôles JavaScript](./javascript-checks.md#running-through-an-ssh-tunnel) pour les
détails.
:::

## La vérification de la clé d'hôte est requise {#host-key-verification-is-required}

Un contrôle SSH ne peut être utilisé comme tunnel **que si son `expected_fingerprint` est
défini**, et l'appel du tunnel vérifie strictement la clé d'hôte du bastion contre elle. Le
tunnel porte le trafic de votre sonde, si bien qu'un bastion non vérifié est un
homme-du-milieu silencieux. Les contrôles SSH sans fingerprint restent sélectionnables mais
désactivés dans le sélecteur, avec une indication.

Un contrôle SSH simple sans fingerprint continue de fonctionner comme contrôle — l'exigence
ne s'applique que lorsqu'il est utilisé comme tunnel.

## Les noms sont résolus par le bastion ou le proxy {#names-are-resolved-by-the-bastion-or-the-proxy}

Le nom d'hôte de la cible est envoyé à travers le tunnel **verbatim** et résolu sur le
bastion ou le proxy, pas par le worker. C'est le but : `internal-api.private` ne signifie
rien pour un résolveur de worker cloud, mais se résout correctement de l'autre côté —
si bien que les noms DNS privés fonctionnent exactement comme quand vous vous connectez en
SSH vous-même.

## Tunnels depuis un emplacement privé (agent déporté) {#tunnels-from-a-private-location-deported-agent}

Un contrôle qui tourne dans un [emplacement privé / agent](./private-locations.md) peut
être tunnelé aussi — le cas classique est un service joignable uniquement par une jump box
**à l'intérieur** de ce même réseau privé. Pour que cela fonctionne, le contrôle SSH
référencé (et, pour une chaîne, **chaque saut**) doit lui-même être **alloué à la même
région privée** :

- **Le contrôle SSH doit couvrir chaque région privée où le contrôle tunnelé tourne.**
  Si votre contrôle tourne dans `@paris`, son contrôle SSH de bastion doit aussi tourner
  dans `@paris`. C'est ce qui garantit que les identifiants du bastion sont déjà scellés aux
  agents de cette région — la dispatch livre l'enveloppe d'identifiants **scellée** à l'agent
  verbatim, et l'agent (destinataire par construction) la descelle avec sa propre clé. Rien
  n'est jamais rechiffré, et aucun identifiant n'atteint jamais un agent d'une région à
  laquelle le contrôle SSH n'est pas alloué.
- **Un bastion surveillé seulement depuis des régions privées ne peut pas servir un contrôle
  cloud.** Un contrôle SSH alloué exclusivement à des régions privées stocke ses identifiants
  *scellés uniquement* — le serveur lui-même ne peut pas les lire, seuls les agents de la
  région le peuvent. Un tel bastion ne peut être tunnelé que par des contrôles qui tournent
  eux aussi exclusivement dans ces régions privées. Pour tunneler aussi depuis une région
  cloud, donnez au contrôle SSH une région cloud également.

Le sélecteur de tunnel du tableau de bord applique la première règle d'emblée : un contrôle
SSH non alloué à une région privée où votre contrôle tourne apparaît **désactivé**, avec la
raison (`not in region @paris`). Modifier les régions d'un contrôle peut de même être rejeté
si cela déplacerait le contrôle quelque part que le contrôle SSH de son tunnel ne couvre pas —
et, dans l'autre sens, restreindre les régions d'un bastion en service est refusé tant que
des dépendants s'y fient encore.

## Latence : `tunnel_setup_ms` {#latency-tunnel_setup_ms}

L'établissement du tunnel (la session SSH, l'authentification du proxy, ou toute la chaîne)
n'est **pas** compté dans le temps de réponse du contrôle. Il est enregistré comme métrique
propre, `tunnel_setup_ms`, dans les métriques du résultat. Sans cette séparation, le
graphique de latence de chaque contrôle tunnelé serait une image de poignées de main SSH
plutôt que du service que vous surveillez.

Chaque exécution appelle sa propre session, attendez-vous donc à un `tunnel_setup_ms` sur
chaque résultat. (Le pooling de connexions est une amélioration à venir.)

## Classification des échecs {#failure-classification}

Un échec du **tunnel** est rapporté distinctement d'un échec de la **cible** :

| Ce qui s'est passé | Résultat |
|---|---|
| Bastion ou proxy injoignable, échec d'auth, clé d'hôte divergente, transfert refusé | `error`, sortie `tunnel failed: …` plus un marqueur `tunnel_failed: true` (et, sur une chaîne, le saut fautif). La cible n'est jamais sondée. |
| Tunnel bon, cible refusée / expirée / renvoyant autre chose | Le résultat normal `down` / `timeout` du contrôle |

Ainsi un bastion cassé se lit comme un bastion cassé, pas comme dix services tombant d'un
coup. (Supprimer automatiquement les alertes des dépendants quand le bastion est en panne
est un développement prévu construit sur cette distinction.)

### Catalogue d'erreurs {#error-catalog}

Quand un contrôle tourne sur un **agent d'emplacement privé**, deux modes d'échec
supplémentaires portent un marqueur `tunnel_failed: true` dans la sortie du résultat :

| Message | Cause | Correction |
|---|---|---|
| `tunnel failed: tunnel check … no longer exists in this organization` | Un contrôle tunnel de la route a été supprimé après la configuration de ce contrôle. | Recréez-le ou détachez le tunnel. |
| `tunnel failed: tunnel check … is not allocated to region @paris` | Un saut a été déplacé hors de la région de l'agent depuis la validation du contrôle. | Réallouez ce contrôle tunnel à la région. |
| `tunnel failed: tunnel: the tunnel chain loops back on itself …` / `… is longer than 4 hops …` | La route a été éditée en boucle ou au-delà de 4 sauts hors de l'API. | Corrigez le `tunnelCheckUid` des sauts listés. |
| `tunnel failed: ssh tunnel check … must set expected_fingerprint …` | Le fingerprint du bastion a été effacé. | Définissez à nouveau `expected_fingerprint` sur le contrôle SSH. |
| `tunnel failed: ssh tunnel credentials not sealed for this agent …` | L'agent n'est pas destinataire des identifiants scellés du bastion (dérive de région, ou identifiants jamais rescellés après l'enrôlement de l'agent). | Réenregistrez les identifiants du contrôle SSH pour qu'ils se scellent aux agents actuels. |
| `tunnel failed: ssh tunnel: not available on this agent …` | L'agent a reçu une tâche tunnelée sans bloc tunnel : écart de version, ou un agent plus ancien que socks5 et les tunnels chaînés à qui une route a été donnée qui n'est pas un seul saut ssh. | Assurez-vous que chaque contrôle tunnel est alloué à la région de l'agent ; mettez l'agent à niveau. |

Celles-ci sont écrites comme un **résultat d'erreur** explicite — la tâche n'est jamais
dispatchée sans son tunnel et n'est jamais sautée en silence, si bien que l'historique du
contrôle explique toujours pourquoi il ne tourne pas.

## Règles et limites {#rules-and-limits}

- Le contrôle référencé doit être **dans la même organisation** et doit être un contrôle
  **`ssh`** (avec **`expected_fingerprint`** défini) ou un contrôle **`socks5`**.
- Les **chaînes** sont limitées à 4 sauts, sans boucles (voir
  [Tunnels chaînés](#chained-tunnels)).
- **Supprimer un contrôle tunnel que d'autres contrôles tunnelent est refusé**
  (`409`), en listant les dépendants. Détachez-les d'abord. La page de détail du contrôle
  tunnel montre la même liste.
- La dépendance est **au niveau de la configuration, pas de l'exécution** : désactiver ou
  mettre en pause le contrôle tunnel n'**arrête** pas les contrôles qui le tunnelent — un
  contrôle tunnel désactivé fonctionne toujours comme tunnel.
- **Les régions doivent s'aligner pour les emplacements privés.** Pour un contrôle tournant
  sur un agent déporté, le contrôle SSH doit être alloué à cette région privée aussi (voir
  [Tunnels depuis un emplacement privé](#tunnels-from-a-private-location-deported-agent)).
  Pour les contrôles ne tournant que dans des régions cloud, les régions du bastion sont
  indépendantes — tant que ses identifiants sont résolubles côté serveur (pas
  scellés uniquement).

## Non couvert {#not-covered}

- **Le pooling.** Chaque exécution appelle sa propre route.
- **Un proxy global au worker** (`ALL_PROXY` pour les contrôles TCP). Les contrôles HTTP
  sortants suivent le [proxy HTTP de l'environnement](./check-types.md#httphttps), jamais
  sur un contrôle tunnelé.
- **Les contrôles UDP et ICMP.** Les tunnels portent du TCP uniquement.
- **Les vérificateurs TCP qui n'appellent pas à travers le tunnel** : `sftp`, `minecraft`,
  et la partie WHOIS de `domain`.
- **Les contrôles navigateur.** Chrome ne peut pas être routé à travers le tunnel, et n'a
  pas d'authentification SOCKS.
