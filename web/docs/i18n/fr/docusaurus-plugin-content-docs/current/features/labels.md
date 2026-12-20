---
sidebar_position: 25
title: Labels
---

# Labels

Un label est un tag `key=value` que vous attachez à un contrôle. Un contrôle peut en porter
un nombre quelconque, ils sont en forme libre, et ils sont cantonnés à votre organisation.
Les labels font deux choses : ils **filtrent** la liste des contrôles et l'API, et ils peuvent
**sélectionner des contrôles sur une page de statut** via une règle d'appartenance de section.

```
env=prod        team=payments        tier=1        public=true
```

## Groupes vs labels {#groups-vs-labels}

Un contrôle appartient à **un seul groupe** et porte **un nombre quelconque de labels**. Utilisez un
groupe pour « ce dont ce contrôle fait partie » — cela pilote l'escalade, la corrélation
d'incidents et les rollups de pages de statut. Utilisez les labels pour « comment je veux trancher la
liste » — ils filtrent, et ils peuvent sélectionner des contrôles sur une page de statut.

| | [Groupes de contrôles](./check-groups.md) | Labels |
|---|---|---|
| Combien par contrôle | 0 ou 1 — exclusif | tout nombre |
| Forme | une entité nommée : nom, slug, description, ordre de tri | paires `key=value` libres |
| Organise la liste des contrôles | oui — la liste est paginée et rendue groupe par groupe | non — filtre seulement |
| Politique d'escalade | un groupe peut en porter une que ses membres héritent | jamais |
| Corrélation d'incidents | oui — les incidents d'un groupe sont montrés ensemble | non |
| Pages de statut | publier un groupe entier comme un seul composant | sélectionner des contrôles dans une section par label |
| SLO, fenêtres de maintenance | peuvent être cantonnés à un groupe | non |

Si vous hésitez entre les deux : un groupe est une décision *organisationnelle* qui
change le comportement, un label est une décision *descriptive* qui change ce que vous pouvez
trouver. La plupart des organisations finissent par utiliser les deux — un contrôle vit dans le groupe
`Payments API` et porte `env=prod`, `team=payments`.

## Règles de clé et de valeur {#key-and-value-rules}

| | Règle |
|---|---|
| Clé | minuscules, commence par une lettre, puis lettres, chiffres ou tirets ; 3 à 51 caractères |
| Valeur | non vide, au plus 200 caractères |

Formellement, la clé doit correspondre à `^[a-z][a-z0-9-]{2,50}$`. Ainsi `env`, `team`,
`cost-center` sont valables ; `os` (trop court), `1abc` (chiffre initial),
`k8s.cluster` (point) et `Env` (majuscule) sont refusés.

La même règle est appliquée en trois endroits — le tableau de bord pendant la saisie, le
validateur Go avant toute écriture, et une contrainte `CHECK` sur les schémas SQLite et
PostgreSQL — si bien qu'un label qu'un fichier de config accepte est un label que la base de
données accepte. Enfreindre la règle répond `VALIDATION_ERROR`, en nommant la clé fautive et la règle.

## Filtrage {#filtering}

Les filtres par label sont en **ET**, et les valeurs sont exactes. Il n'y a pas de wildcard ni de
correspondance partielle.

```bash
# Checks that are BOTH env=prod AND team=payments
curl -H "Authorization: Bearer $TOKEN" \
  'http://localhost:4000/api/v1/orgs/default/checks?labels=env:prod,team:payments'
```

Un contrôle labellisé `env=staging` ne correspond jamais à `env=prod`. Si vous voulez « prod ou
staging », faites deux requêtes, ou utilisez un label dont vous contrôlez la valeur, tel que
`tier=1`.

La liste des contrôles du tableau de bord expose le même filtre, et le conserve dans l'URL, si
bien qu'une liste filtrée est un lien que vous pouvez partager ou mettre en favori.

## Autocomplétion {#autocomplete}

`GET /orgs/:org/labels` répond avec les labels que votre organisation utilise réellement, pour
qu'une UI ou un script puisse suggérer au lieu de deviner.

```bash
# Distinct keys in use, most-used first
curl -H "Authorization: Bearer $TOKEN" \
  'http://localhost:4000/api/v1/orgs/default/labels'

# Distinct values for one key
curl -H "Authorization: Bearer $TOKEN" \
  'http://localhost:4000/api/v1/orgs/default/labels?key=env'
```

Les deux formes acceptent `q` (un filtre de préfixe) et `limit` (1-200), et chaque entrée
porte le nombre de contrôles distincts l'utilisant. Le CLI encapsule le même endpoint :

```bash
sp labels list
sp labels list --key env
```

## Définir des labels {#setting-labels}

### Dans le tableau de bord {#in-the-dashboard}

Le formulaire du contrôle a un champ **Labels**, sur le contrôle lui-même, à côté de **Group**.
Tapez une clé, puis une valeur ; les clés et valeurs existantes sont suggérées depuis l'endpoint
d'autocomplétion ci-dessus.

### Via l'API {#through-the-api}

Les labels sont une simple map sur le contrôle. Un `PATCH` remplace toute la map, donc envoyez
chaque label que vous voulez que le contrôle conserve :

```bash
curl -X PATCH http://localhost:4000/api/v1/orgs/default/checks/payments-api \
  -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"labels": {"env": "prod", "team": "payments", "public": "true"}}'
```

### En config as code {#in-config-as-code}

Le document d'export porte `labels` comme une map sous chaque contrôle, si bien que les labels sont
relus dans une pull request comme tout le reste :

```yaml
checks:
  - slug: payments-api
    type: http
    config:
      url: https://acme.com/api/health
    labels:
      env: prod
      team: payments
      public: "true"
```

`sp apply -f config.yaml` les réconcilie. Un label présent sur l'instance mais
absent du fichier est retiré sur les contrôles que le manifeste possède — ce qui est
l'objet du [config as code](./config-as-code.md), mais bon à savoir avant votre premier apply.

Citez `"true"` et autres scalaires YAML qui sinon se parseraient en booléen
ou en nombre : une valeur de label est toujours une chaîne.

## Publier des contrôles avec un label {#publishing-checks-with-a-label}

Une section d'une [page de statut](./status-pages.md) peut porter une règle d'appartenance, et la
règle utile est **By label** : chaque contrôle portant toutes les paires `key=value`
données devient un composant dans cette section, maintenant et à l'avenir.

Le motif recommandé est un label d'opt-in que vous contrôlez, tel que `public=true`.
Il inverse le risque : avec une règle « tous les contrôles », un contrôle que vous créez est publié
sauf si vous pensez à l'en empêcher ; avec un label, un contrôle est privé jusqu'à ce que quelqu'un
ajoute délibérément le label — et la décision de publication vit sur le contrôle, à côté de
la personne qui sait si le service peut être nommé sans risque.

Les contrôles internes ne sont jamais appariés par une règle d'appartenance, quels que soient les
labels qu'ils portent.

Une règle sur une page **publique** publie les contrôles correspondants sur l'internet public,
y compris ceux créés plus tard. Lisez
[Sections dynamiques](./status-pages.md#dynamic-sections) avant d'en activer une.

## Là où les labels ne s'appliquent *pas* {#where-labels-do-not-apply}

Les labels sont descriptifs ; rien n'alerte sur eux. Ils n'affectent pas l'escalade, la
corrélation d'incidents, le périmètre des SLO ni le ciblage des fenêtres de maintenance — tout cela est
adressé par contrôle ou par [groupe](./check-groups.md).
