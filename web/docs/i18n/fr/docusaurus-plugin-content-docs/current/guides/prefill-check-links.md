---
sidebar_position: 2
title: Partager des liens de contrôle pré-remplis
---

# Partager des liens de contrôle pré-remplis

La page de **création** d'un contrôle peut être pré-remplie à partir de paramètres de requête
d'URL, pour permettre de transmettre à quelqu'un un lien unique qui ouvre le formulaire de
création avec la cible, la planification et les métadonnées déjà renseignées. C'est idéal pour
les boutons « Ajoutez ceci à la surveillance » dans vos README, runbooks, sorties CLI et
écrans d'accueil vides.

Le formulaire est uniquement **pré-rempli** — rien n'est enregistré tant que l'utilisateur
n'a pas revu les valeurs et cliqué sur **Create check**. Le pré-remplissage s'applique
uniquement à la page de création (`/checks/new`) ; la page d'édition ne lit jamais les
paramètres de requête.

## Forme de l'URL {#url-shape}

```
https://solidping.io/d/orgs/<org>/checks/new?<params>
```

Remplacez `<org>` par le slug de votre organisation, et `solidping.io` par votre propre hôte
si vous êtes auto-hébergé.

## Paramètres pris en charge {#supported-parameters}

| Paramètre | Exemple | Correspond à |
| --- | --- | --- |
| `checkType` | `checkType=http` | Type de contrôle |
| `checkName` | `checkName=API%20health` | Nom |
| `checkSlug` | `checkSlug=api-health` | Slug |
| `checkPeriod` | `checkPeriod=60` | Intervalle du contrôle, en **secondes** |
| `httpUrl` / `url` | `httpUrl=https://example.com` | URL cible |
| `httpMethod` | `httpMethod=POST` | Méthode HTTP |
| `host` | `host=db.example.com` | Hôte |
| `port` | `port=5432` | Port |
| `domain` | `domain=example.com` | Domaine |
| `username` | `username=probe` | Nom d'utilisateur (HTTP : pré-remplit le nom d'utilisateur Basic Auth) |
| `database` | `database=app` | Base de données |
| `expectedStatus` | `expectedStatus=204` | Statut HTTP attendu |
| `timeout` | `timeout=10` | Délai d'expiration par sonde, en **secondes** (1–30) |
| `label` | `label=env:prod` | Étiquette(s) — voir ci-dessous |
| `region` | `region=us1,eu2` | Régions — voir ci-dessous |
| `group` | `group=production` | Groupe, par son **slug** |
| `confirmationPeriod` | `confirmationPeriod=120` | Période de confirmation d'incident, en **secondes** |
| `recoveryPeriod` | `recoveryPeriod=120` | Période de récupération d'incident, en **secondes** |
| `section` | `section=flapping` | Déplier + faire défiler jusqu'à une section repliable |

### Étiquettes {#labels}

Les étiquettes utilisent des paires `key:value`. Répétez le paramètre, ou séparez les valeurs
par des virgules, ou les deux :

```
?label=env:prod&label=team:infra
?label=env:prod,team:infra
```

### Régions {#regions}

Les régions sont désignées par leur slug. Séparez par des virgules ou répétez le paramètre
singulier `region` :

```
?region=us1,eu2
?region=us1&region=eu2
```

### Lien profond vers une section {#deep-linking-a-section}

Le formulaire de création regroupe les options moins courantes dans des sections repliables.
Passez `section=<nom>` pour en ouvrir une et y faire défiler au chargement — pratique quand
un lien porte précisément sur, par exemple, le réglage du flapping :

```
?section=flapping
```

Noms des sections : `organization`, `dependencies`, `incident-tracking`,
`flapping`, `advanced`.

## Exemple {#example}

Surveiller un endpoint HTTP toutes les 30 secondes, en attendant un `204`, étiqueté
`env:staging`, dans un groupe nommé `edge` :

```
https://solidping.io/d/orgs/acme/checks/new?checkType=http&url=https://staging.example.com/health&checkPeriod=30&expectedStatus=204&label=env:staging&group=edge
```

Les paramètres inconnus ou malformés sont ignorés, et un slug de `group` non reconnu laisse
simplement le groupe non défini — le formulaire s'ouvre quand même.
