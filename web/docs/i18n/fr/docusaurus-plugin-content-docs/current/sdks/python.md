---
sidebar_position: 1
slug: /python
title: Python
---

# Python

Le SDK Python officiel, [`solidping` sur PyPI](https://pypi.org/project/solidping/)
([source](https://github.com/fclairamb/solidping-python)), gère les contrôles,
les incidents, les pages de statut, les fenêtres de maintenance et les canaux
de notification depuis Python sans écrire d'appels HTTP. Tout le reste de l'API
REST se trouve à un `sp.request(...)` près.

## Installation {#install}

```bash
pip install solidping
```

Python 3.14 ou ultérieur. La seule dépendance est `httpx` ; le client est
synchrone.

## Démarrage rapide {#quickstart}

Créez un token d'accès personnel dans SolidPing et exportez-le :

```bash
export SOLIDPING_TOKEN=pat_...
export SOLIDPING_ORG=acme
```

```python
from solidping import SolidPing

sp = SolidPing()  # reads SOLIDPING_URL, SOLIDPING_ORG, SOLIDPING_TOKEN

# Create a check
check = sp.checks.create(name="Website", config={"url": "https://acme.com"})
print(check.slug, check.status)

# List the checks that are down
for check in sp.checks.list(status="down"):
    print(check.name)

# Acknowledge every open incident
for incident in sp.incidents.list(state="active"):
    sp.incidents.acknowledge(incident.uid)
```

## Configuration {#configuration}

Chaque réglage est un argument de `SolidPing(...)` ou une variable
d'environnement :

| Argument       | Environnement     | Défaut                |
|----------------|-------------------|-----------------------|
| `url`          | `SOLIDPING_URL`   | `https://solidping.io` |
| `org`          | `SOLIDPING_ORG`   | requis                |
| `token`        | `SOLIDPING_TOKEN` | requis                |
| `timeout`      |                   | 30 (secondes)         |
| `max_retries`  |                   | 2                     |

Le client est aussi un gestionnaire de contexte (`with SolidPing() as sp:`) et
possède une méthode `close()`.

## Ressources {#resources}

`sp.checks`, `sp.incidents`, `sp.status_pages`, `sp.maintenance_windows` et
`sp.channels`. Leurs méthodes sont `list`, `get`, `create`, `update` et
`delete` là où l'API les propose, plus les actions de la ressource :
`sp.checks.run_now(id)`, `sp.incidents.acknowledge(id)`, `unacknowledge`,
`snooze`, `unsnooze` et `resolve`.

Les arguments sont les noms de champs de l'API, inchangés
(`sp.checks.create(name=..., config=...)`), et l'organisation n'est jamais un
argument. Les résultats sont des objets avec les noms de champs de l'API comme
attributs et une méthode `to_dict()`. `list` renvoie un itérateur qui suit le
curseur de pagination pour vous. Un champ que le SDK ne connaît pas encore est
conservé (`to_dict()` le renvoie, et il est lisible comme attribut), et une
valeur d'énumération inconnue, comme un type de contrôle plugin, est acceptée.

## Erreurs {#errors}

```python
import solidping
from solidping import SolidPing

sp = SolidPing(url="https://solidping.acme.com", org="acme", token="...", timeout=10, max_retries=0)

try:
    sp.checks.get("missing")
except solidping.NotFoundError:
    print("no such check")
except solidping.APIError as e:
    print(e.status, e.code, e.title, e.detail)
```

Tout ce que le SDK lève est un `SolidPingError`. Une `APIError` porte `status`,
`code`, `title`, `detail` et `fields` (les champs invalides d'une erreur de
validation). Les sous-classes sont `AuthenticationError` (401),
`PermissionDeniedError` (403), `NotFoundError` (404), `ValidationError` (400,
422), `ConflictError` (409) et `RateLimitError` (429). Un statut sans
sous-classe est une `APIError` simple, quel que soit son `code`.
`APIConnectionError` signifie que le serveur n'a pas pu être joint,
`APITimeoutError` (une sous-classe de celui-ci) qu'il n'a pas répondu à temps.

## Reprises et délai d'expiration {#retries-and-timeout}

Les erreurs de connexion, les délais d'expiration, les 429 et les 5xx sont
retentés deux fois avec backoff exponentiel et gigue. Un 429 attend son
`Retry-After`. Un `POST` n'est retenté que sur un 429, car l'API n'a pas de clé
d'idempotence. `max_retries=0` désactive les reprises. Le délai d'expiration
est de 30 secondes par défaut.

## Endpoints que le SDK ne couvre pas {#endpoints-the-sdk-does-not-cover}

```python
regions = sp.request("GET", "/api/v1/orgs/acme/regions")
```

`request(method, path, body=None, params=None)` utilise la même
authentification, les mêmes reprises et les mêmes erreurs, et renvoie le JSON
décodé.

## Débogage {#debugging}

`SOLIDPING_LOG=debug` journalise chaque requête et le statut de sa réponse sur
stderr (via le logger `solidping`). Le token n'est jamais journalisé.
