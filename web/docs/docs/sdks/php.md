---
sidebar_position: 3
slug: /php
title: PHP
---

# PHP

The official PHP SDK, [`solidping/solidping` on Packagist](https://packagist.org/packages/solidping/solidping)
([source](https://github.com/fclairamb/solidping-php)), manages checks, incidents, status pages,
maintenance windows and notification channels from PHP without writing HTTP calls. Anything else in
the REST API is one `$sp->request(...)` away.

## Install

```bash
composer require solidping/solidping
```

PHP 8.4 or later, with the `curl` and `json` extensions. No other dependency, and every call is
synchronous. Authentication is a personal access token (create one in SolidPing, `pat_...`).

## Quickstart

Create a personal access token in SolidPing and export it:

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

The resources are `checks`, `incidents`, `statusPages`, `maintenanceWindows` and `channels`. They
have `list`, `get`, `create`, `update` and `delete` where the API has them, plus the actions of the
resource (`checks->runNow()`, `incidents->acknowledge()`, `unacknowledge()`, `snooze()`,
`unsnooze()`, `resolve()`). Arguments are the API fields, with the same names. Results are typed
objects with the API field names as properties; `toArray()` gives the whole payload, and a field the
SDK does not know yet is kept there. `list()` returns a generator that follows the pages for you,
lazily.

## Explicit configuration and errors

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

Every exception extends `\SolidPing\Exception\SolidPingException`. API errors are
`ApiException` (`status`, `errorCode`, `title`, `detail`, `fields`) with a subclass per case:
`NotFoundException` (404), `AuthenticationException` (401), `PermissionDeniedException` (403),
`ValidationException` (400, 422), `ConflictException` (409) and `RateLimitException` (429).
`ConnectionException` and its subclass `TimeoutException` cover the network.

## Retries and timeout

A request is retried twice by default, with exponential backoff, on connection errors, timeouts,
429 and 5xx. A 429 waits for `Retry-After` (at most 60 seconds). A `POST` is retried only on 429,
because the API has no idempotency key. `max_retries` changes it, `0` disables it. The default
timeout is 30 seconds, `timeout` changes it (seconds).

## An endpoint the SDK does not cover yet

```php
$regions = $sp->request('GET', '/api/v1/orgs/acme/regions');
```

`request()` has the same authentication, retries and errors, and returns the decoded JSON. `{org}`
in the path is replaced by the organization.

## Debugging

`SOLIDPING_LOG=debug` writes one line per request (method, path, status, duration, attempt) to the
PHP error log, which is `STDERR` on the command line. The token is never logged. The `logger`
option takes a callable, or any object with a `debug(string $message)` method (a PSR-3 logger
works), instead.

The SDK identifies itself with `User-Agent: solidping-php/<version>`.
