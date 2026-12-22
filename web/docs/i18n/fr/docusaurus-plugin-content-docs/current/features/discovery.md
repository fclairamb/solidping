---
sidebar_position: 15
title: Découverte réseau
---

# Découverte réseau

La découverte transforme ce que contient la cible d'un contrôle en contrôles
suggérés : les conteneurs d'un hôte Docker, les hôtes et ports ouverts d'une
plage réseau, les workloads d'un cluster Kubernetes, les appareils derrière une
Freebox. C'est un démarrage plus rapide que d'ajouter les contrôles un par un,
et cet inventaire reste à jour : ce qui apparaît est suggéré, ce qui disparaît
est signalé parti. Elle se trouve sous **Organisation → Découverte** dans le
tableau de bord (`/orgs/:org/organization/discovery`).

La découverte est **réservée aux administrateurs** : l'activer sur un
contrôle, promouvoir un contrôle découvert, relancer un listage et écarter des
résultats exigent un administrateur (ou propriétaire) de l'organisation. Les
autres membres n'accèdent pas du tout à la page : elle se trouve dans la
section Organisation, réservée aux administrateurs de bout en bout.

## Contrôles qui listent {#checks-that-list}

*Depuis v0.73.*

Chaque source de découverte est un contrôle dont le type sait lister. Le
contrôle s'exécute comme d'habitude ; son listage s'exécute comme une tâche de
worker du contrôle, dans chaque région depuis laquelle le contrôle s'exécute.

| Type de contrôle | Liste | Suggère | Parti après (défaut) | Contrôles promus |
|---|---|---|---|---|
| `docker` | Les conteneurs de son hôte Docker | Un contrôle `docker` par conteneur, un contrôle par port publié | 2 listages | Dépendent du contrôle source |
| [`lan-scan`](./check-types.md#lan-scan) | Les hôtes d'une plage réseau et leurs ports ouverts | Un ping par hôte qui répond à l'ICMP, un contrôle HTTP ou TCP par port ouvert | 4 listages | Autonomes |
| `kubernetes` | Les Deployments et ReplicaSets nus de son cluster, dans chaque namespace que la connexion voit | Des contrôles sur les workloads et leurs endpoints accessibles | 2 listages | Dépendent du contrôle source |
| `freebox_line` | Les appareils que la Freebox appairée connaît derrière elle, sondés comme un hôte LAN | Un ping par appareil joignable, un contrôle par port ouvert | 4 listages | Autonomes |
| [`pterodactyl`](./check-types.md#pterodactyl) | Les serveurs de jeu que sa clé d'API client voit sur le panneau | Un contrôle `pterodactyl` par serveur, et un contrôle Minecraft ou A2S sur son port de jeu quand l'egg indique le jeu | 2 listages | Le contrôle de serveur dépend du contrôle source, le contrôle de jeu est autonome |

Un listage `lan-scan` ou Freebox ne fait que lister des hôtes : l'état du
contrôle source ne dit rien d'eux, donc les contrôles promus depuis eux sont
autonomes. Une API de cluster en panne dit quelque chose de chaque workload
derrière elle, donc les contrôles promus depuis un listage Kubernetes en
dépendent, comme les contrôles d'un hôte Docker.

Le listage `freebox_line` demande la même autorisation d'appairage que le
contrôle : sans elle, le listage échoue avec `FREEBOX_NOT_GRANTED` et l'état de
listage du contrôle l'affiche. Le listage `kubernetes` utilise la connexion au
cluster du contrôle.

Un contrôle de serveur `pterodactyl` promu depuis le listage d'un panneau
reprend la clé d'API du contrôle du panneau, quand les deux visent la même URL
de panneau. Une clé chiffrée dans le navigateur pour un emplacement privé ne
peut pas être copiée : la promotion répond 409 et le contrôle de serveur se
crée à la main.

Pour en créer un, **Organisation → Découverte → Nouveau contrôle d'inventaire**
ouvre le formulaire de contrôle sur le type choisi. Tout contrôle existant de
ces types peut aussi lister : activez la section **Découverte** de son
formulaire.

### Réglages de la découverte {#discovery-settings}

La découverte s'active avec la clé `discovery` de la configuration du
contrôle :

```json
{
  "cidrs": ["192.168.1.0/24"],
  "discovery": { "schedule": "periodic", "period": "1h", "goneAfter": 4 }
}
```

| Clé | Défaut | Signification |
|---|---|---|
| `enabled` | `true` quand la clé est présente | `false` garde les réglages mais arrête de lister. |
| `schedule` | `periodic` | `periodic` liste une fois par `period`, après un résultat up. `manual` ne liste que sur **Découvrir maintenant**. |
| `period` | `15m` | Fréquence des listages d'un contrôle périodique, de `5m` à `24h`. Refusé avec `manual`. |
| `goneAfter` | Selon le type (tableau ci-dessus) | Nombre de listages complets consécutifs qui peuvent manquer une chose avant qu'elle soit partie, de `1` à `30`. Refusé avec `manual`. |
| `autoCreate` | `off` | `docker` seulement : `labeled` ou `all` [crée aussi les contrôles](#automatic-checks) des conteneurs. Refusé avec `manual`. |
| `address` | Aucune | `docker` seulement : le nom d'hôte ou l'IP où répondent les [ports publiés](#docker-host-address). |

**Un contrôle manuel est un instantané.** Il ne liste que quand un
administrateur clique sur **Découvrir maintenant** (ou appelle l'API). Un
listage demandé ainsi ne compte aucun manque, donc un contrôle manuel ne
signale jamais rien comme parti : ce qu'il a trouvé reste suggéré jusqu'à sa
promotion ou son rejet, et un contrôle promu depuis lui n'est jamais signalé
**Disparu de la source**. C'est ce que demande un coup d'œil ponctuel sur un
réseau. Pour que les choses vieillissent et disparaissent, utilisez
`periodic`. `schedule` est proposé pour chaque type qui sait lister. Comme
`period` et `goneAfter` n'auraient aucun effet sur un contrôle manuel, envoyer
l'un d'eux avec `"schedule": "manual"` est refusé avec `400`.

### Listages LAN {#lan-listings}

Un contrôle `lan-scan` est peu coûteux à exécuter : son exécution ne sonde
rien. Il est up quand la plage peut être analysée là où le contrôle
s'exécute, et down avec la raison sinon (un agent qui n'analyse pas les
réseaux, une plage hors de sa liste autorisée, une politique de sortie qui
refuse les cibles privées). C'est le listage qui sonde le réseau : une tâche
par contrôle et par région, une page par tranche de 128 adresses, 64 sondes à
la fois, une seconde par sonde, au plus 10 minutes par page. Une plage couvre
au plus 16 777 216 adresses.

- **Sur une localisation privée**, un listage LAN ne s'exécute que sur un
  agent démarré avec `SP_AGENT_DISCOVERY_ENABLED=true`, et seulement pour une
  plage incluse dans son `SP_AGENT_DISCOVERY_CIDRS` : voir
  [Analyser le réseau de la localisation](./private-locations.md#scan-the-locations-network).
  Le listage attend un tel agent ; quand la localisation n'en a aucun, son
  état indique `no_capable_worker`.
- **Sur le serveur**, un listage LAN s'exécute là où la politique de sortie
  autorise les cibles privées (le défaut en auto-hébergé). Sous une
  [politique de sortie](../configuration/egress-policy.md#discovery) qui les
  refuse (SaaS, ou `SP_EGRESS_ALLOW_PRIVATE=false`), le contrôle est down : le
  serveur n'analyse pas les réseaux, et une localisation privée est le seul
  moyen de lister un LAN.
- **En SaaS**, les adresses qu'un listage LAN sonde comptent dans une limite
  quotidienne (`maxDiscoveryAgentAddressesPerDay`, 65 536 par jour UTC),
  prélevée tranche par tranche. Un listage qui l'épuise s'arrête comme
  **Incomplet** (`quota_exceeded`) et ne signale rien comme parti. Les
  serveurs auto-hébergés n'ont pas de limite.
- Un hôte doit être manqué par `goneAfter` listages complets consécutifs, 4
  par défaut, avant de compter comme parti : les appareils vont et viennent.

### Venir des analyses {#coming-from-scans}

Les analyses de découverte des versions précédentes n'existent plus depuis
v0.73 : un contrôle de listage remplace chacune d'elles.

| Analyse | Remplacée par |
|---|---|
| LAN | Un contrôle `lan-scan` sur la plage, sur une localisation privée pour un réseau distant |
| Conteneurs | Un contrôle `docker` avec la découverte activée |
| Freebox | La découverte sur le contrôle `freebox_line` de la box |
| Kubernetes | La découverte sur un contrôle `kubernetes` du cluster |

Une analyse ponctuelle est un contrôle avec `"schedule": "manual"`. La mise à
jour termine les analyses encore en attente ou en cours. Les lignes des
analyses passées restent : la page Découverte les liste sous **Issus
d'anciens scans**, et elles peuvent toujours être promues ou écartées. Les
routes d'analyse de l'API (`/discovery/types`, `/discovery/scans` et
au-dessous) sont supprimées.

## Résultats et promotion des contrôles {#findings-and-promoting-checks}

Les choses découvertes sont regroupées (par hôte, conteneur ou workload
Kubernetes) et chaque groupe porte des indices propres à la source : ports
ouverts et accessibilité ICMP pour les hôtes LAN et Freebox, image, état et
santé pour les conteneurs, et kind, nombres de réplicas ready et désirés et
endpoints accessibles pour Kubernetes.

Au sein d'un groupe, vous pouvez sélectionner des contrôles suggérés
individuellement, ou sélectionner le groupe entier, puis **Promote selected**
pour les créer comme vrais contrôles. Un contrôle déjà promu ne peut plus être
sélectionné ni ignoré. **Dismiss** masque un seul contrôle suggéré, ou un
groupe entier, sans le promouvoir. Le rejet tient : les listages suivants ne
suggèrent plus la chose tant qu'un administrateur ne l'a pas restaurée
(`POST /api/v1/orgs/:org/discovery/checks/:uid/restore`). Une chose trouvée
deux fois est une seule ligne : un listage met à jour les lignes qu'il avait
trouvées.

## Créer les contrôles automatiquement {#automatic-checks}

*Depuis la v0.75.*

Un contrôle `docker` qui liste peut aussi créer les contrôles de ses
conteneurs : un nouveau conteneur est surveillé sans que personne ne le
promeuve. C'est désactivé par défaut. Un admin l'active dans la section
**Découverte** du formulaire du contrôle : **Créer les contrôles
automatiquement**.

| Réglage | `autoCreate` | Crée des contrôles pour |
|---|---|---|
| **Jamais, seulement suggérer** | `off` (par défaut) | Rien : un admin promeut les suggestions |
| **Pour les conteneurs avec un label** | `labeled` | Les conteneurs qui portent `solidping.auto=true` ou au moins un label `solidping.check.<key>` |
| **Pour tous les conteneurs** | `all` | Tous les conteneurs, sauf ceux qui portent `solidping.enable=false` |

### Un exemple complet {#a-complete-example}

SolidPing surveille l'hôte Docker sur lequel il tourne. Le socket est monté, et
le conteneur rejoint le groupe qui le possède (`stat -c %g /var/run/docker.sock`
donne le numéro, `988` ici) :

```yaml
services:
  solidping:
    image: ghcr.io/fclairamb/solidping:latest
    ports:
      - "4000:4000"
    volumes:
      - solidping-data:/data
      - /var/run/docker.sock:/var/run/docker.sock:ro
    group_add:
      - "988"

  web:
    image: acme/web
    labels:
      solidping.name: "Acme website"
      solidping.check.home: "http://web:8080/healthz"
      solidping.check.db: "tcp://db:5432"

  db:
    image: postgres:17
    labels:
      solidping.auto: "true"

  scratch:
    image: acme/scratch
    labels:
      solidping.enable: "false"

volumes:
  solidping-data:
```

Créez ensuite un contrôle `docker` sans nom de conteneur (il surveille le démon
Docker lui-même), activez les suggestions dans la section **Découverte**, puis
choisissez un mode. Les mêmes réglages dans la config du contrôle :

```json
{
  "host": "unix:///var/run/docker.sock",
  "discovery": { "period": "5m", "autoCreate": "labeled", "address": "192.168.1.10" }
}
```

Les noms `web` et `db` des URL fonctionnent parce que SolidPing partage le
réseau Compose de ces services. Depuis un autre réseau, utilisez une adresse que le serveur,
ou l'agent de la localisation du contrôle, peut joindre.

### Labels {#labels}

| Label | Effet |
|---|---|
| `solidping.enable=false` | Ne rien suggérer ni créer pour ce conteneur, quel que soit le mode |
| `solidping.auto=true` | Créer les contrôles automatiques de ce conteneur |
| `solidping.check.<key>=<url>` | Un contrôle sur cette URL : `http://`, `https://` ou `tcp://host:port`. À répéter avec une autre `<key>` pour plusieurs contrôles |
| `solidping.name=<text>` | Nom utilisé à la place de celui du conteneur |
| `solidping.period=<duration>` | Période des contrôles de ce conteneur (`30s`, `5m`), à la création seulement |

Une `<key>` compte 1 à 31 lettres minuscules, chiffres et tirets, et ne commence
pas par un tiret. Elle identifie le contrôle : changez l'URL et le contrôle est
mis à jour, changez la clé et c'est un autre contrôle. Un label inutilisable est
ignoré, et les suggestions du contrôle source disent lequel et pourquoi. Une URL
avec des identifiants ou une référence `${...}` est refusée.

### Ce qui est créé {#what-is-created}

- Un contrôle `docker` sur le conteneur : en marche, et sain quand son image a
  un `HEALTHCHECK`.
- Un contrôle par label `solidping.check.<key>` ou, sans aucun, un contrôle par
  port TCP publié. Un contrôle HTTP sur un port publié accepte les statuts
  `2XX`, `3XX` et `4XX`, car une page de connexion ou une racine absente prouve
  quand même que le service répond. Une URL explicite garde la règle habituelle
  d'un [contrôle HTTP](./check-types.md#httphttps).

En mode `all`, un conteneur sans label doit être présent dans deux listages
de suite avant que ses contrôles soient créés : un `docker run --rm` ponctuel ne
crée rien.

Chaque contrôle dépend du contrôle source, rejoint son groupe et s'exécute dans
sa région. Le badge **Automatique** le signale dans les suggestions, et son
historique dit quel contrôle l'a créé. Le supprimer suffit pour qu'il ne
revienne pas. Quand le quota de contrôles de
l'organisation est atteint, les autres conteneurs restent des suggestions, le
contrôle source le dit, et le listage suivant reprend.

![Un conteneur avec ses contrôles automatiques et un label ignoré](/img/features/discovery-automatic-checks.webp)

### Pourquoi les ports publiés ont besoin d'une adresse {#docker-host-address}

Un socket Docker ne dit pas où répondent les ports publiés, et `127.0.0.1` est
le conteneur SolidPing lui-même. Renseignez **Adresse de l'hôte Docker** (la clé
`address`), un nom d'hôte ou une IP sans schéma ni port. Un point d'accès
`tcp://` donne son propre hôte : le champ ne sert alors qu'à en utiliser un
autre. Sans adresse, les ports publiés restent des suggestions qu'un admin peut
promouvoir. Un port publié seulement sur la boucle locale de l'hôte
(`127.0.0.1:8080:80`) reste aussi une suggestion.

### Quand un conteneur s'arrête, disparaît ou revient {#when-a-container-stops-goes-away-or-comes-back}

| Le conteneur est | Ses contrôles automatiques |
|---|---|
| Arrêté ou planté | Continuent, passent en panne et alertent |
| Supprimé, pendant `goneAfter` listages de suite | Sont mis en pause, jamais supprimés |
| Recréé avec le même nom | Reprennent au listage suivant |

Mettez en pause ou relancez vous-même un tel contrôle et le choix vous revient :
la découverte n'y touche plus. Un contrôle promu à la main est seulement signalé
disparu, jamais mis en pause.

### Limites {#limits}

- Le contrôle doit s'exécuter dans une seule région, et lister selon un
  calendrier : `manual` ne voit jamais qu'un conteneur a été supprimé.
- Sur une [localisation privée](./private-locations.md), l'agent doit être aussi récent
  que cette fonction. Un plus ancien ne liste pas les conteneurs arrêtés : les
  contrôles sont créés mais jamais mis en pause, et le contrôle source dit que
  l'agent doit être mis à jour.
- Un conteneur est vu au listage suivant, 5 minutes au plus tôt, ou avec
  **Découvrir maintenant**.

## Depuis un contrôle {#from-a-check}

*Depuis v0.73.*

Un contrôle peut aussi lister ce que contient sa cible. Un contrôle `docker`
avec la découverte activée liste les conteneurs de son hôte Docker, et
chaque conteneur en marche devient des contrôles suggérés : un contrôle
`docker` sur le conteneur, sur le même hôte, et un contrôle par port TCP publié.
Le listage s'exécute comme une tâche de worker du contrôle, dans chaque région
d'où le contrôle s'exécute : un contrôle épinglé sur une localisation privée
liste depuis l'agent de cette localisation, avec les identifiants que le
contrôle utilise déjà.

Activez-la avec la clé `discovery` de la configuration du contrôle (voir
[Réglages de la découverte](#discovery-settings)) :

```json
{
  "host": "tcp://10.0.0.5:2376",
  "containerName": "web",
  "discovery": { "period": "15m", "goneAfter": 2 }
}
```

Seul un administrateur de l'organisation peut ajouter, modifier ou retirer la
clé `discovery` (403 sinon). Un membre qui modifie un autre champ du contrôle
la conserve telle quelle. Seuls les types capables de lister l'acceptent :
`docker`, `lan-scan`, `kubernetes`, `freebox_line` et `pterodactyl`.

Ce qu'un listage trouve suit la chose dans le temps :

- **Nouveau** : suggéré, pas encore promu. Une chose renommée à sa source
  garde ses lignes : un conteneur est connu par son nom.
- **Promu** : promu en contrôle. Pour une source Docker ou Kubernetes, la
  promotion ajoute une dépendance forte du nouveau contrôle sur son contrôle
  source, si bien qu'un incident sur l'hôte Docker regroupe les conteneurs
  qu'il porte. Promouvez avec `"relations": {"<uid>": "autonomous"}` pour ne
  pas créer la dépendance. Les contrôles promus depuis un hôte LAN ou Freebox
  sont autonomes.
- **Parti** : une chose promue manquée par `goneAfter` listages complets
  consécutifs. Une suggestion jamais promue est supprimée à la place. Un
  listage en échec, interrompu ou demandé avec **Découvrir maintenant** ne
  compte aucun manque, et une chose revue repart de zéro. Depuis la
  v0.75, un conteneur arrêté n'est pas parti : seul un conteneur supprimé l'est.
- **Rejeté** : masqué jusqu'à sa restauration, à travers tous les listages
  suivants.

Désactiver la découverte supprime les suggestions du contrôle, garde les
contrôles promus depuis lui et leurs dépendances, et efface leurs marques
« parti ». Supprimer le contrôle supprime ses suggestions, et supprimer un
contrôle promu rejette sa ligne, pour que la chose ne soit plus suggérée
d'elle-même.

### Dans le tableau de bord {#in-the-dashboard}

*Depuis v0.73.*

**L'activer.** Dans le formulaire d'un contrôle dont le type sait lister
(`docker`, `lan-scan`, `kubernetes`, `freebox_line`, `pterodactyl`), l'interrupteur **Suggérer des contrôles pour ce que ce
contrôle trouve** suit les champs de la cible. Seul un admin peut le modifier ;
un membre le voit en lecture seule et enregistre le contrôle sans y toucher.
Interrupteur activé :

- **Quand** : **Selon une fréquence** (le défaut) ou **Seulement à ma
  demande** (la clé `schedule`). Le second masque les deux champs ci-dessous
  et indique que rien de ce que trouve le contrôle n'est jamais signalé
  disparu.
- **Inventorier toutes les** : 5 minutes, 15 minutes, 1 heure, 6 heures ou
  24 heures (la clé `period`).
- **Disparu après** : de 1 à 30 inventaires sans la chose (la clé
  `goneAfter`). L'indication en dessous donne la durée obtenue : 2 inventaires
  toutes les 15 minutes signalent un conteneur disparu après 30 minutes.
  Augmentez-la pour ce qui va et vient.

Une ligne sous les champs indique d'où le contrôle fait l'inventaire. Pour une
localisation privée dont aucun agent ne déclare la découverte depuis un
contrôle, un avertissement prévient que le contrôle n'y fera pas d'inventaire
tant qu'un agent n'est pas mis à jour ou autorisé
(`SP_AGENT_CHECK_DISCOVERY_ENABLED`).

![La section Découverte du formulaire d'un contrôle](/img/features/discovery-check-form.webp)

**La liste Depuis des contrôles.** **Organisation → Découverte** liste
chaque contrôle avec la découverte activée : une ligne
par contrôle et par région, avec l'endroit où il s'exécute, le dernier
inventaire (son heure et le nombre de choses qu'il contenait), et le nombre de
suggestions nouvelles, promues et disparues. Une ligne qui ne fait plus
d'inventaire dit pourquoi (aucun agent ne peut inventorier, le dernier
inventaire a échoué, l'organisation a trop de suggestions), et un inventaire
partiel affiche **Incomplet**. Une ligne ouvre les suggestions de son contrôle.
**Nouveau contrôle d'inventaire** ouvre le formulaire de contrôle sur un type
qui sait lister. Sous la liste, **Issus d'anciens scans** regroupe les lignes
trouvées par les analyses des versions précédentes, tant qu'il en reste à
promouvoir ou écarter.

**Les suggestions d'un contrôle.** Une page par contrôle, avec les onglets
**Nouveaux**, **Promus**, **Disparus** et **Écartés**, chacun avec son
nombre. Les suggestions sont regroupées par chose (un conteneur), une ligne par
contrôle suggéré :

- Sélectionnez des lignes puis **Promouvoir la sélection**. Chaque nouvelle
  ligne porte sa relation à la source : **Dépend de la source** (une
  dépendance forte au contrôle source), ou **Autonome** pour ne pas créer la
  dépendance.
- **Écartez** une ligne, ou tout un groupe : elle passe dans **Écartés** et y
  reste à travers tous les inventaires suivants. **Restaurer** la ramène dans
  **Nouveaux**.
- **Découvrir maintenant** refait l'inventaire sans attendre la période, et la
  page se met à jour quand il se termine. Si un inventaire tourne encore, elle
  le dit. **Ouvrir le contrôle** mène au contrôle source.

![Les suggestions d'un contrôle, regroupées par chose](/img/features/discovery-check-suggestions.webp)

**La page du contrôle source** porte une carte **Découverte** pour un admin :
le dernier inventaire par région, le nombre de choses inventoriées, nouvelles,
promues et disparues, un lien vers les suggestions, **Découvrir maintenant**,
et les contrôles qui en dépendent, avec leur statut et, pour ceux que la source
ne liste plus, depuis quand.

**La page d'un contrôle promu** porte une carte **Découverte** : **Trouvé par**
mène au contrôle source, avec la relation, la dernière fois que la chose a été
vue, et si la découverte tient le contrôle à jour. Quand vous avez modifié un
champ que la découverte gère, la carte le dit (**Pas mis à jour par la
découverte : nom modifié à la main**), et une mise à jour refusée par le
contrôle affiche son message.

**Disparu de la source.** Quand la chose a disparu, un bandeau sur la page du
contrôle promu nomme la source et le nombre d'inventaires après lequel elle a
été signalée. Le contrôle continue de s'exécuter (sauf si la découverte
l'[a créé](#automatic-checks) : il est alors en pause), et le bandeau disparaît si la
chose revient. **Mettre en pause** et **Supprimer le contrôle** agissent
dessus, avec leurs confirmations habituelles. Dans la liste des contrôles, un
tel contrôle porte un badge **Disparu de la source**, et le lien **Disparus de
la source** au-dessus de la liste n'affiche qu'eux. Une version écrite par la
découverte apparaît dans l'historique du contrôle comme faite par
**Découverte**, avec sa raison.

### Un contrôle promu suit sa source {#a-promoted-check-follows-its-source}

*Depuis v0.73.*

Un contrôle promu reste en phase avec la chose qu'il surveille. Quand un
listage trouve la chose modifiée à sa source, un conteneur renommé par
exemple, la découverte met à jour les champs qu'elle gère sur le contrôle :

- le nom du contrôle ;
- les champs de configuration qui nomment la chose : `containerName` pour un
  contrôle `docker`, `port` pour un contrôle `tcp`, `url` pour un contrôle
  `http`, et `host` pour un contrôle `tcp` quand l'adresse de l'hôte Docker est
  renseignée ou qu'un label le nomme.

Elle ne touche à rien d'autre : ni le slug (il figure dans les URL, les badges
et les manifestes), ni le type, la période, les régions, les labels, ni les
dépendances. Retirer la dépendance à la source est un choix qui vous reste :
la découverte ne la rajoute jamais.

**Un champ que vous avez modifié vous appartient.** La découverte retient la
valeur qu'elle a mise dans chaque champ. Si le contrôle ne contient plus cette
valeur, quelqu'un l'a modifiée, et la découverte laisse ce champ tranquille
pour de bon tout en continuant de mettre à jour les autres. Un nom donné à la
promotion compte comme une modification dès le premier jour. Chaque mise à jour
est une version du contrôle, avec l'origine `system` et une raison qui commence
par `discovery:`. Restaurer la version d'avant est une modification de votre
part : la découverte garde la valeur restaurée.

**Les contrôles gérés comme du code** (le label `solidping-managed`) ne sont
jamais mis à jour : leur manifeste les possède, et la prochaine application
annulerait la modification.

Une mise à jour que le contrôle refuse (sa validation échoue) laisse le
contrôle tel quel ; elle est retentée quand la source change de nouveau.

**Disparu de la source.** Une chose promue manquée par `goneAfter` listages
complets consécutifs est signalée disparue. Le contrôle continue de
s'exécuter et garde ses incidents : à vous de décider de le mettre en pause ou
de le supprimer. Seul un contrôle que la découverte
[a créé elle-même](#automatic-checks) est mis en pause. Le signalement s'efface de lui-même quand la chose est de
nouveau listée.

La route d'un contrôle, et la liste avec `with=discovery`, l'affichent dans
l'objet `discovery` du contrôle :

```json
"discovery": {
  "sourceCheckUid": "b81d2f47-...",
  "sourceRegion": "@home",
  "relation": "depends",
  "lastSeenAt": "2026-12-19T00:10:00Z",
  "missingSince": null,
  "goneAt": null,
  "reconcileError": null,
  "handEdited": ["name"]
}
```

`goneAt` est renseigné une fois le contrôle disparu de sa source,
`reconcileError` dit pourquoi la dernière mise à jour a été refusée (`managed`
pour un contrôle géré comme du code), et `handEdited` liste les champs que la
découverte laisse tranquilles. Listez les contrôles disparus de leur source
avec `GET /api/v1/orgs/:org/checks?goneFromSource=true`.

### Les listages dans l'API {#listings-in-the-api}

Le tableau de bord les affiche (voir plus haut). Par l'API :

- `GET /api/v1/orgs/:org/discovery/sources` : les contrôles avec la découverte
  activée, avec leur `schedule` et leur état de listage par région (dernier
  démarrage, dernier succès, erreur, nombre d'éléments, lignes par état).
- `GET /api/v1/orgs/:org/discovery/checks?sourceCheckUid=<uid>&state=new,promoted,gone,dismissed` :
  les lignes trouvées par un contrôle. Sans `state`, les lignes rejetées
  restent masquées. Avec `fromScans=true` au lieu de `sourceCheckUid`, les
  lignes des analyses passées.
- `POST /api/v1/orgs/:org/checks/:checkUid/discovery/run` : **Découvrir
  maintenant**, quelle que soit la période, dans chaque région du contrôle ou
  dans celle nommée par `{"region": "..."}`. La réponse `202` donne le
  résultat par région : `listing_active` quand un listage tourne encore,
  `no_capable_worker` quand aucun agent de la localisation ne peut lister.

Un état de listage peut porter une erreur : `no_capable_worker` (aucun agent
de la localisation ne déclare la capacité `check-discovery` ; nouvel essai une
période plus tard), `list_failed`, `payload_rejected` (une page était mal
formée, trop grande ou contenait une clé en double ; rien n'en est enregistré)
et `inventory_full` (l'organisation détient 20 000 suggestions ; promouvez ou
rejetez-en). Deux erreurs de la [création automatique](#automatic-checks)
n'arrêtent pas le listage : `check_quota_reached` et `agent_outdated`. Un listage LAN ajoute `discovery_disabled` (l'agent n'a pas été
démarré avec `SP_AGENT_DISCOVERY_ENABLED`), `discovery_not_allowed` (la plage
est hors de `SP_AGENT_DISCOVERY_CIDRS`), `egress_refused` et
`quota_exceeded`, et un listage Freebox `FREEBOX_NOT_GRANTED`.

## API {#api}

Référence complète des endpoints, tous sous `/api/v1/orgs/:org/discovery/...` :
`GET /sources`, `GET /checks`, `POST /checks/promote`,
`DELETE /checks/:uid` (rejet), `POST /checks/:uid/restore`, et
`POST /api/v1/orgs/:org/checks/:checkUid/discovery/run`. La référence de l'API
générée documente chaque schéma de requête et de réponse sous le tag
**Discovery**.
