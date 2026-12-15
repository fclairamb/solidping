---
sidebar_position: 3
slug: /php
title: PHP
---

# PHP

Le SDK PHP officiel, [`solidping/solidping` sur Packagist](https://packagist.org/packages/solidping/solidping)
([source](https://github.com/fclairamb/solidping-php)), gère les contrôles, les
incidents, les pages de statut, les fenêtres de maintenance et les canaux de
notification depuis PHP sans écrire d'appels HTTP. Tout le reste de l'API REST
se trouve à un `$sp->request(...)` près.

## Installation {#install}

```bash
composer require solidping/solidping
```

PHP 8.4 ou ultérieur, avec les extensions `curl` et `json`. Aucune autre
dépendance, et chaque appel est synchrone. L'authentification est un token
d'accès personnel (créez-en un dans SolidPing, `pat_...`).

## Démarrage rapide {#quickstart}

Créez un token d'accès personnel dans SolidPing et exportez-le :

```bash
export SOLIDPING_TOKEN=pat_...
export SOLIDPING_ORG=acme
```


```php
$sp = new \SolidPing\Client(); // reads SOLIDPING_URL, SOLIDPING_ORG, SOLIDPING_TOKEN

// Create a check
$check = $sp->checks->create(['name' => 'Website', 'config' => ['url' => 'https://acme.com']]);
echo $check->slug, ' ', $check->status, "\n";

// List the checks that are down
foreach ($sp->checks->list(['status' => 'down']) as $check) {
    echo $check->name, "\n";
}

// Acknowledge every open incident
foreach ($sp->incidents->list(['state' => 'active']) as $incident) {
    $sp->incidents->acknowledge($incident->uid);
}
```

Les ressources sont `checks`, `incidents`, `statusPages`, `maintenanceWindows`
et `channels`. Elles ont `list`, `get`, `create`, `update` et `delete` là où
l'API les propose, plus les actions de la ressource (`checks->runNow()`,
`incidents->acknowledge()`, `unacknowledge()`, `snooze()`, `unsnooze()`,
`resolve()`). Les arguments sont les champs de l'API, avec les mêmes noms. Les
résultats sont des objets typés avec les noms de champs de l'API comme
propriétés ; `toArray()` donne la charge utile complète, et un champ que le SDK
ne connaît pas encore y est conservé. `list()` renvoie un générateur qui suit
les pages pour vous, paresseusement.

## Configuration explicite et erreurs {#explicit-configuration-and-errors}

```php
$sp = new \SolidPing\Client([
    'url' => 'https://solidping.acme.com',
    'org' => 'acme',
    'token' => '...',
    'timeout' => 10,
    'max_retries' => 0,
]);

try {
    $sp->checks->get('missing');
} catch (\SolidPing\Exception\NotFoundException $e) {
    echo "no such check\n";
} catch (\SolidPing\Exception\ApiException $e) {
    echo $e->status, ' ', $e->errorCode, ' ', $e->getMessage(), "\n";
}
```

Chaque exception étend `\SolidPing\Exception\SolidPingException`. Les erreurs
d'API sont des `ApiException` (`status`, `errorCode`, `title`, `detail`,
`fields`) avec une sous-classe par cas : `NotFoundException` (404),
`AuthenticationException` (401), `PermissionDeniedException` (403),
`ValidationException` (400, 422), `ConflictException` (409) et
`RateLimitException` (429). `ConnectionException` et sa sous-classe
`TimeoutException` couvrent le réseau.

## Reprises et délai d'expiration {#retries-and-timeout}

Une requête est retentée deux fois par défaut, avec backoff exponentiel, sur
les erreurs de connexion, les délais d'expiration, les 429 et les 5xx. Un 429
attend `Retry-After` (au plus 60 secondes). Un `POST` n'est retenté que sur un
429, car l'API n'a pas de clé d'idempotence. `max_retries` le modifie, `0` le
désactive. Le délai d'expiration par défaut est de 30 secondes, `timeout` le
modifie (en secondes).

## Un endpoint que le SDK ne couvre pas encore {#an-endpoint-the-sdk-does-not-cover-yet}

```php
$regions = $sp->request('GET', '/api/v1/orgs/acme/regions');
```

`request()` a la même authentification, les mêmes reprises et les mêmes
erreurs, et renvoie le JSON décodé. `{org}` dans le chemin est remplacé par
l'organisation.

## Débogage {#debugging}

`SOLIDPING_LOG=debug` écrit une ligne par requête (méthode, chemin, statut,
durée, tentative) dans le journal d'erreurs PHP, qui est `STDERR` en ligne de
commande. Le token n'est jamais journalisé. L'option `logger` accepte un
callable, ou tout objet doté d'une méthode `debug(string $message)` (un logger
PSR-3 convient), à la place.

Le SDK s'identifie avec `User-Agent: solidping-php/<version>`.
