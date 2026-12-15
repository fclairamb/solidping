---
sidebar_position: 11
title: Dépendances entre contrôles
---

# Dépendances entre contrôles

Lorsqu'un service central tombe, tout ce qui repose sur lui tombe aussi. Sans
dépendances, vous recevez une notification par contrôle : « la base de données
est en panne », puis « l'API est en panne », « le tableau de bord est en
panne », « le worker est en panne ». Une **dépendance** indique à SolidPing
qu'un contrôle repose sur un autre, de sorte qu'une cascade déclenche une
notification **une seule fois**, pour la cause racine.

## Dépend de, dont dépend {#depends-on-depended-on-by}

Une dépendance relie un contrôle **parent** à un contrôle **enfant** :
l'enfant dépend du parent. La carte **Dépendances** de la page d'un contrôle
montre les deux directions :

- **Dépend de** : les parents de ce contrôle. Lorsqu'ils tombent, ce contrôle
  est censé tomber aussi.
- **Dont dépend** : les enfants de ce contrôle. Ils tombent lorsque celui-ci
  tombe.

Utilisez **Edit** sur la carte pour ajouter ou retirer des parents. Les
dépendances ne peuvent pas former de cycle : un contrôle ne peut jamais
finir par dépendre de lui-même, directement ou par l'intermédiaire d'autres
contrôles.

Les mêmes arêtes sont dessinées à l'échelle de l'organisation, avec le statut
actuel de chaque contrôle et les anneaux d'incident qui marquent la racine
d'une cascade, sur la page [Arbre de dépendances](./dependency-tree.md).
Utilisez la carte pour répondre à « à quoi ce contrôle est-il connecté ? » ;
utilisez le graphe pour voir la forme du système et l'origine d'une panne.

## Dépendances dures et souples {#hard-and-soft-dependencies}

Chaque dépendance possède un type :

| Type | Ce que cela signifie | Effet sur les notifications |
|------|---------------|------------------|
| **Hard** | Une défaillance du parent provoque la défaillance de l'enfant. | Tant que le parent a un incident ouvert, l'incident de l'enfant est toujours créé, mais il **ne notifie pas** : il est rattaché (rollup) à l'incident du parent. |
| **Soft** | Les deux contrôles sont liés, mais aucun ne provoque l'autre. | Aucun. L'enfant notifie normalement. Les dépendances souples documentent la relation et apparaissent dans le graphe de dépendances. |

## Fonctionnement du rattachement (rollup) {#how-rollup-works}

Lorsqu'un contrôle enfant ouvre un incident alors qu'un parent dur (ou un
parent d'un parent) a un incident ouvert démarré peu avant, l'incident de
l'enfant lui est rattaché et ses notifications sont supprimées. Cela
fonctionne dans les deux sens : si le parent confirme sa panne **après** ses
enfants, leurs incidents sont rattachés à ce moment-là, et les étapes
d'escalade qui ne se sont pas encore déclenchées sont annulées.

Pendant qu'un parent dur est encore en train de confirmer une défaillance, un
enfant en échec attend avant d'ouvrir son incident, de sorte que le rapport du
parent parte en premier et seul. La liste **Dépend de** affiche un avertissement
lorsqu'un enfant confirme bien plus vite que son parent ne peut détecter la
même panne : rien n'est cassé, mais une notification sur l'enfant peut alors
arriver plus tard que ce que sa propre période de confirmation laisse penser.

Lorsque le parent se rétablit :

- un enfant qui s'est lui aussi rétabli reste silencieux : il ne notifie jamais
  pour cette panne ;
- un enfant qui est **toujours en échec** a un problème à lui : son incident
  commence à notifier normalement.

Les fenêtres de maintenance s'appliquent toujours : un enfant en maintenance
n'ouvre aucun incident.

## Déclarer des dépendances en code {#declaring-dependencies-as-code}

Dans un document [config-as-code](./config-as-code.md) (extrait), un contrôle
liste ses parents par slug :

```yaml
checks:
  - slug: api
    type: http
    config:
      url: https://api.acme.com/health
    dependsOn:
      - parentSlug: database
        kind: hard
      - parentSlug: cache
        kind: soft
        description: Slower without it
```

Les mêmes arêtes peuvent être gérées via l'API :
`GET`, `POST`, `PATCH` et `DELETE` sur
`/api/v1/orgs/{org}/checks/{check}/dependencies`, et le graphe de toute
l'organisation avec
`GET /api/v1/orgs/{org}/dependencies` (ajoutez `?format=mermaid` pour un
flowchart Mermaid, voir [Exporter vers Mermaid](./dependency-tree.md#export-to-mermaid)).
