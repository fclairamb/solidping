---
sidebar_position: 15
title: Découverte réseau
---

# Découverte réseau

La découverte analyse un réseau à la recherche d'hôtes supervisables et
transforme ce qu'elle trouve en contrôles suggérés — un démarrage plus rapide
que l'ajout de contrôles un par un. Vous la trouvez sous **Organization →
Discovery** dans le tableau de bord
(`/orgs/:org/organization/discovery`).

La découverte est **réservée aux administrateurs** : lancer une analyse,
promouvoir un contrôle découvert, annuler une analyse et ignorer des résultats
nécessitent tous un administrateur d'organisation (ou un propriétaire). Les
autres membres ne peuvent pas accéder du tout à la page — elle se trouve dans
la section Organization, réservée aux administrateurs de bout en bout.

**Une seule analyse peut s'exécuter à la fois par organisation** ; le
démarrage d'une nouvelle analyse alors qu'une autre est encore en cours ou en
attente est refusé jusqu'à ce que vous arrêtiez la première ou attendiez sa
fin.

## Sources {#sources}

| Source | Analyse | Nécessite |
|---|---|---|
| LAN | Une ou plusieurs plages CIDR, p. ex. `192.168.1.0/24` | Rien de plus |
| Containers | Un ou plusieurs endpoints compatibles Docker (`unix:///var/run/docker.sock` ou `tcp://host:2375`) | Rien de plus |
| Freebox | Les périphériques connus d'une Freebox appairée | Un canal d'intégration Freebox accordé |
| Kubernetes | Les workloads et leurs endpoints dans un ou plusieurs namespaces | Une connexion à un cluster Kubernetes |

Freebox et Kubernetes n'apparaissent comme méthodes d'analyse sélectionnables
qu'une fois l'intégration/connexion correspondante créée.

Sous une [politique d'egress](../configuration/egress-policy.md#discovery) qui
refuse les cibles privées (le défaut SaaS, ou `SP_EGRESS_ALLOW_PRIVATE=false`
sur un serveur auto-hébergé), le serveur n'offre que les sources qu'il peut
exécuter sans risque :

| Source | Auto-hébergé (défaut) | Cibles privées refusées | SaaS |
|---|---|---|---|
| LAN | Disponible | Seulement depuis une [localisation privée](./private-locations.md#scan-the-locations-network) | Seulement depuis une [localisation privée](./private-locations.md#scan-the-locations-network) |
| Containers | Disponible | `tcp://` uniquement, via la politique | Non proposée |
| Freebox | Disponible | Hôtes listés depuis la box, sans sondage | Hôtes listés depuis la box, sans sondage |
| Kubernetes | Disponible | Serveurs d'API publics uniquement | Serveurs d'API publics uniquement |

Une source non proposée est masquée dans le formulaire d'analyse, et son
démarrage via l'API renvoie `403 DISCOVERY_NOT_AVAILABLE`. Le LAN fait
exception : il reste dans le formulaire, et l'analyse nécessite alors une
localisation privée (ci-dessous).

### Options d'analyse LAN {#lan-scan-options}

En plus de la liste des CIDR, une section **Advanced options** expose les ports
(séparés par des virgules, valeurs par défaut si vide), le délai d'expiration
par sondage (p. ex. `1s`, `500ms`, défaut `1s`) et la concurrence (défaut
`64` ; le formulaire la limite à `256`, quoiqu'il s'agisse d'une garde-fou de
l'interface plutôt que d'un plafond appliqué par le serveur). Une plage
estimée à plus de 4096 adresses affiche un avertissement indiquant que
l'analyse peut prendre de plusieurs heures à plusieurs jours, car les grandes
plages sont découpées en tranches bornées analysées progressivement.

### Options d'analyse Kubernetes {#kubernetes-scan-options}

Choisissez une connexion de cluster et, facultativement, une liste de
namespaces séparés par des virgules — laissez-la vide pour analyser tous les
namespaces visibles par la connexion.

Chaque analyse exige de confirmer *« I confirm I own or have permission to
scan the listed network(s) »* avant de pouvoir démarrer.

### Lancer une analyse LAN depuis une localisation privée {#running-a-lan-scan-from-a-private-location}

Par défaut, une analyse LAN s'exécute sur le worker in-process (l'hôte du
serveur). Pour analyser un réseau que le serveur ne peut pas atteindre, ou un
réseau qu'il n'est pas autorisé à analyser, choisissez une [localisation
privée](./private-locations.md#scan-the-locations-network) dans le champ
**Run from** du formulaire d'analyse. L'agent de la localisation effectue
alors le sondage, à l'intérieur de son propre réseau, et uniquement sur les
plages autorisées par son opérateur.

- Seules les analyses LAN peuvent s'exécuter depuis une localisation.
  Containers, Freebox et Kubernetes s'exécutent toujours sur le serveur.
- Le sélecteur ne liste que les localisations privées. Une localisation dont
  l'agent ne signale pas la découverte est désactivée tant que son opérateur
  n'a pas défini `SP_AGENT_DISCOVERY_ENABLED=true` sur l'agent.
- Lorsque le serveur ne peut pas analyser lui-même le LAN (voir le tableau
  ci-dessus), **Server** n'est pas proposé et une localisation est requise.
- Lancer une analyse depuis une localisation nécessite une appartenance
  administrateur à l'organisation, et est refusé pendant l'impersonnalisation
  d'un utilisateur.
- Une analyse LAN du serveur et une analyse depuis une localisation ne peuvent
  pas s'exécuter en même temps dans une même organisation.
- Sous SaaS, les adresses analysées depuis les localisations comptent dans une
  limite quotidienne (`maxDiscoveryAgentAddressesPerDay`, 65 536 par jour UTC).
  Les serveurs auto-hébergés n'ont aucune limite.
- La page d'analyse indique **Runs from @dc1**, et les contrôles promus depuis
  celle-ci s'exécutent depuis cette localisation.
- Si l'agent refuse une tranche (plage non autorisée, découverte désactivée),
  la carte de progression affiche les tranches en échec avec la raison, et un
  événement `discovery.chunk_refused` est consigné.

## Cycle de vie {#lifecycle}

Une analyse passe par `pending` → `running` → `success` ou `failed`. Pendant
l'exécution d'une analyse LAN (du type à tranches), une carte de progression
affiche les tranches terminées sur le total, ainsi que les compteurs en cours
des groupes et contrôles trouvés jusqu'ici, et elle peut être arrêtée — les
tranches en file d'attente sont abandonnées avant de démarrer, et les tranches
déjà en cours sont activement annulées (le worker s'en aperçoit dans son
intervalle de polling), et non laissées jusqu'à leur terme. Pour une analyse
lancée depuis une localisation privée, l'agent s'arrête à son prochain
heartbeat, 30 secondes au plus.

## Résultats et promotion des contrôles {#findings-and-promoting-checks}

Les hôtes découverts sont regroupés (par hôte, conteneur ou workload
Kubernetes) et chaque groupe porte des indices propres à la source : ports
ouverts et accessibilité ICMP pour LAN/Freebox, image/état/santé pour les
conteneurs, et kind, nombres de réplicas ready/désirés et endpoints
accessibles pour Kubernetes.

Au sein d'un groupe, vous pouvez sélectionner des contrôles suggérés
individuellement, ou sélectionner le groupe entier, puis **Promote selected**
pour les créer comme vrais contrôles. Un contrôle déjà promu ne peut plus être
sélectionné ni ignoré. **Dismiss** masque un seul contrôle suggéré, ou un groupe entier, sans le
promouvoir. Le rejet tient : les analyses et les listages suivants ne
suggèrent plus la chose tant qu'un administrateur ne l'a pas restaurée
(`POST /api/v1/orgs/:org/discovery/checks/:uid/restore`). Une chose trouvée
deux fois est une seule ligne : une analyse relancée met à jour les lignes
qu'elle avait trouvées.

## Depuis un contrôle {#from-a-check}

*Depuis v0.73.*

Un contrôle peut aussi lister ce que contient sa cible. Un contrôle `docker`
avec la découverte activée liste les conteneurs en cours d'exécution de son
hôte Docker, et chaque conteneur devient des contrôles suggérés : un contrôle
`docker` sur le conteneur, sur le même hôte, et un contrôle par port publié.
Le listage s'exécute comme une tâche de worker du contrôle, dans chaque région
d'où le contrôle s'exécute : un contrôle épinglé sur une localisation privée
liste depuis l'agent de cette localisation, avec les identifiants que le
contrôle utilise déjà.

Activez-la avec la clé `discovery` de la configuration du contrôle :

```json
{
  "host": "tcp://10.0.0.5:2376",
  "containerName": "web",
  "discovery": { "period": "15m", "goneAfter": 2 }
}
```

| Clé | Défaut | Signification |
|---|---|---|
| `enabled` | `true` quand la clé est présente | `false` garde les réglages mais arrête de lister. |
| `period` | `15m` | Fréquence des listages, de `5m` à `24h`. Un listage démarre après un résultat up, une fois par période. |
| `goneAfter` | `2` pour Docker | Nombre de listages complets consécutifs qui peuvent manquer une chose avant qu'elle soit partie, de `1` à `30`. |

Seul un administrateur de l'organisation peut ajouter, modifier ou retirer la
clé `discovery` (403 sinon). Un membre qui modifie un autre champ du contrôle
la conserve telle quelle. Seuls les types capables de lister l'acceptent :
`docker` aujourd'hui.

Ce qu'un listage trouve suit la chose dans le temps :

- **Nouveau** : suggéré, pas encore promu. Une chose renommée à sa source
  garde ses lignes : un conteneur est connu par son nom.
- **Promu** : promu en contrôle. La promotion ajoute une dépendance forte du
  nouveau contrôle sur son contrôle source, si bien qu'un incident sur l'hôte
  Docker regroupe les conteneurs qu'il porte. Promouvez avec
  `"relations": {"<uid>": "autonomous"}` pour ne pas créer la dépendance.
- **Parti** : une chose promue manquée par `goneAfter` listages complets
  consécutifs. Une suggestion jamais promue est supprimée à la place. Un
  listage en échec, interrompu ou demandé avec **Découvrir maintenant** ne
  compte aucun manque, et une chose revue repart de zéro.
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
(`docker` aujourd'hui), l'interrupteur **Suggérer des contrôles pour ce que ce
contrôle trouve** suit les champs de la cible. Seul un admin peut le modifier ;
un membre le voit en lecture seule et enregistre le contrôle sans y toucher.
Interrupteur activé, deux champs :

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

**La liste Depuis des contrôles.** **Organisation → Découverte** liste,
au-dessus des analyses, chaque contrôle avec la découverte activée : une ligne
par contrôle et par région, avec l'endroit où il s'exécute, le dernier
inventaire (son heure et le nombre de choses qu'il contenait), et le nombre de
suggestions nouvelles, promues et disparues. Une ligne qui ne fait plus
d'inventaire dit pourquoi (aucun agent ne peut inventorier, le dernier
inventaire a échoué, l'organisation a trop de suggestions), et un inventaire
partiel affiche **Incomplet**. Une ligne ouvre les suggestions de son contrôle.

**Les suggestions d'un contrôle.** Une page par contrôle, avec les onglets
**Nouveaux**, **Promus**, **Disparus** et **Écartés**, chacun avec son
nombre. Les suggestions sont regroupées par chose (un conteneur), une ligne par
contrôle suggéré :

- Sélectionnez des lignes puis **Promouvoir la sélection**. Chaque nouvelle
  ligne porte sa relation à la source : **Dépend de la source** par défaut (une
  dépendance forte au contrôle source), ou **Autonome** pour ne pas créer la
  dépendance.
- **Écartez** une ligne, ou tout un groupe : elle passe dans **Écartés** et y
  reste à travers tous les inventaires suivants. **Restaurer** la ramène dans
  **Nouveaux**.
- **Découvrir maintenant** refait l'inventaire sans attendre la période, et la
  page se met à jour quand il se termine. Si un inventaire tourne encore, elle
  le dit. **Ouvrir le contrôle** mène au contrôle source.

La page d'une analyse a le même onglet **Écartés** et le même bouton
**Restaurer**.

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
été signalée. Le contrôle continue de s'exécuter, et le bandeau disparaît si la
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
  `http`.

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
de le supprimer. Le signalement s'efface de lui-même quand la chose est de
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
  activée, et leur état de listage par région (dernier démarrage, dernier
  succès, erreur, nombre d'éléments, lignes par état).
- `GET /api/v1/orgs/:org/discovery/checks?sourceCheckUid=<uid>&state=new,promoted,gone,dismissed` :
  les lignes trouvées par un contrôle. Sans `state`, les lignes rejetées
  restent masquées.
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
rejetez-en).

## API {#api}

Référence complète des endpoints, tous sous `/api/v1/orgs/:org/discovery/...` :
`GET /types`, `GET /scans`, `POST /scans`, `GET /scans/:jobUid` et
`POST /scans/:jobUid/cancel`. La référence de l'API générée documente chaque
schéma de requête et de réponse sous le tag **Discovery**.
