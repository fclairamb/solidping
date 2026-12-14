---
sidebar_position: 2
slug: /typescript
title: TypeScript
---

# TypeScript

Le SDK TypeScript officiel, [`solidping` sur npm](https://www.npmjs.com/package/solidping)
([source](https://github.com/fclairamb/solidping-typescript)), gère les contrôles, incidents,
pages de statut, fenêtres de maintenance et canaux de notification depuis Node, Deno et Bun
sans écrire d'appels HTTP. Tout le reste de l'API REST est à un `sp.request(...)` près.

## Installation {#install}

```bash
npm install solidping
```

Node 24 ou supérieur, Deno ou Bun. Il ne fonctionne que côté serveur : un jeton n'a rien à
faire dans un navigateur. Il n'y a aucune dépendance d'exécution (le `fetch` intégré est
utilisé).

## Démarrage rapide {#quickstart}

Créez un jeton d'accès personnel dans SolidPing et exportez-le :

```bash
export SOLIDPING_TOKEN=pat_...
export SOLIDPING_ORG=acme
```

```ts
import SolidPing from 'solidping';

const sp = new SolidPing(); // reads SOLIDPING_URL, SOLIDPING_ORG, SOLIDPING_TOKEN

// Create a check
const check = await sp.checks.create({ name: 'Website', config: { url: 'https://acme.com' } });
console.log(check.slug, check.status);

// List the checks that are down
for await (const check of sp.checks.list({ status: 'down' })) {
  console.log(check.name);
}

// Acknowledge every open incident
for await (const incident of sp.incidents.list({ state: 'active' })) {
  await sp.incidents.acknowledge(incident.uid);
}
```

## Configuration {#configuration}

Le client est dédié à une seule organisation et s'authentifie avec un jeton d'accès
personnel. Chaque option a une variable d'environnement de repli :

| Option       | Variable d'environnement | Défaut                 |
| ------------ | -------------------- | ---------------------- |
| `url`        | `SOLIDPING_URL`      | `https://solidping.io` |
| `org`        | `SOLIDPING_ORG`      | requis                 |
| `token`      | `SOLIDPING_TOKEN`    | requis                 |
| `timeout`    |                      | `30000` (millisecondes) |
| `maxRetries` |                      | `2`                    |

## Ressources {#resources}

`sp.checks`, `sp.incidents`, `sp.statusPages`, `sp.maintenanceWindows` et `sp.channels`, avec
`list`, `get`, `create`, `update` et `delete` là où l'API les propose, plus `checks.upsert`,
`checks.runNow` et les actions d'incident `acknowledge`, `unacknowledge`, `snooze`, `unsnooze`
et `resolve`. Les arguments utilisent les noms de champs de l'API ; les résultats sont des
objets simples typés par des interfaces, et un champ ou une valeur d'énumération inconnue
(un type de contrôle de plugin tel que `x-gopher`) est conservé, pas rejeté.
`list` renvoie un itérable asynchrone qui suit le curseur de pagination pour vous.

## Erreurs {#errors}

Chaque erreur étend `SolidPingError`. Une error renvoyée par l'API est une `APIError` portant
`status`, `code`, `title`, `detail` et `fields`, avec une sous-classe par cas :
`NotFoundError` (404), `AuthenticationError` (401), `PermissionDeniedError` (403),
`ValidationError` (400, 422), `ConflictError` (409) et `RateLimitError` (429).
`APIConnectionError` et `APITimeoutError` couvrent le réseau.

```ts
import SolidPing, { APIError, NotFoundError } from 'solidping';

const sp = new SolidPing({
  url: 'https://solidping.acme.com',
  org: 'acme',
  token: '...',
  timeout: 10_000, // milliseconds
  maxRetries: 0,
});

try {
  await sp.checks.get('missing');
} catch (e) {
  if (e instanceof NotFoundError) {
    console.log('no such check');
  } else if (e instanceof APIError) {
    console.log(e.status, e.code, e.title, e.detail);
  } else {
    throw e;
  }
}
```

## Reprises et délais d'expiration {#retries-and-timeouts}

Les erreurs de connexion, les délais d'expiration, les 429 et les 5xx sont retentés deux fois
avec backoff exponentiel et jitter. Un 429 attend `Retry-After`. Un `POST` n'est retenté que
sur 429, l'API n'ayant pas de clé d'idempotence. `maxRetries: 0` désactive les reprises.
Chaque tentative expire après `timeout` millisecondes.

## Endpoints non couverts par le SDK {#endpoints-the-sdk-does-not-cover}

`request()` appelle n'importe quel endpoint avec la même authentification, les mêmes reprises
et les mêmes erreurs :

```ts
const regions = await sp.request('GET', '/api/v1/orgs/acme/regions');
```

## Débogage {#debugging}

`SOLIDPING_LOG=debug` écrit chaque requête, son statut de réponse et chaque reprise sur
stderr. Le jeton n'est jamais journalisé. Les requêtes portent
`User-Agent: solidping-typescript/<version>`.
