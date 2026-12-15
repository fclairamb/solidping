---
sidebar_position: 5.6
title: Proxy HTTP sortant
---

# Proxy HTTP sortant

Lorsque le seul chemin d'un worker vers le web passe par un proxy HTTP, définissez les variables
d'environnement habituelles sur le processus SolidPing (le serveur, ou l'agent de localisation
privée qui exécute les contrôles) :

| Variable | Signification |
|----------|---------|
| `HTTP_PROXY` | Proxy pour les cibles `http://` (et `ws://`) |
| `HTTPS_PROXY` | Proxy pour les cibles `https://` (et `wss://`). Il ne retombe pas sur `HTTP_PROXY` : définissez les deux lorsqu'un seul proxy fait tout |
| `NO_PROXY` | Hôtes séparés par des virgules qui contournent le proxy : un domaine (`acme.com` correspond aussi à ses sous-domaines, `.acme.com` uniquement eux), une IP, un CIDR (`10.0.0.0/8`), `host:port`, ou `*` pour aucun proxy du tout |

Les variantes en minuscules (`http_proxy`, …) fonctionnent aussi, lues de la manière dont le
`net/http` de Go les lit. Il n'y a aucun réglage propre à SolidPing. Les cibles en loopback et
`localhost` ne passent jamais par le proxy.

Les identifiants vont dans l'URL du proxy :

```bash
HTTPS_PROXY=http://monitoring:s3cret@proxy.acme.com:3128
HTTP_PROXY=http://monitoring:s3cret@proxy.acme.com:3128
NO_PROXY=.internal.acme.com,10.0.0.0/8
```

Le proxy est propre à chaque processus : chaque agent de localisation privée lit son propre
environnement.

## Uniquement sous une politique d'egress permissive {#only-under-a-permissive-egress-policy}

Les contrôles utilisent le proxy uniquement lorsque la
[politique d'egress](/configuration/egress-policy) n'est **pas** en mode contraignant, c'est-à-dire
lorsque le processus autorise les cibles privées (`SP_EGRESS_ALLOW_PRIVATE=true`, le défaut sur
les instances auto-hébergées et sur les agents). Sous une politique contraignante, le proxy est
ignoré pour les contrôles : la politique doit voir l'adresse à laquelle un contrôle se connecte
pour pouvoir refuser une adresse non publique, et un proxy la masquerait. SolidPing journalise
alors un avertissement au démarrage :

```
HTTP_PROXY / HTTPS_PROXY are set but checks ignore them: the egress policy is enforcing ...
```

Définissez `SP_EGRESS_ALLOW_PRIVATE=true` pour faire passer les contrôles par le proxy.

## Quels contrôles passent par le proxy {#which-checks-go-through-it}

| Contrôle | Via le proxy |
|-------|-------------------|
| Sondes HTTP, Prometheus, crawl, HTTP/1.1 et HTTP/2 | Oui, y compris avec `verifySsl: false` et un `ipVersion` épinglé (le pin s'applique alors à la connexion vers le proxy) |
| WebSocket | Oui |
| `http` / `fetch` et `websocket` JavaScript | Oui |
| Domaine (lookups RDAP) | Oui |
| Navigateur | Oui, voir ci-dessous |
| HTTP/3 | Non : QUIC est de l'UDP, qu'un proxy HTTP ne peut pas transporter |
| TCP, et les sockets `tcp` JavaScript | Non (le support SOCKS5 est suivi séparément) |
| UDP, ICMP (ping), DNS | Non |
| Contrôles tunnellés (`tunnelCheckUid`) | Non : le tunnel SSH est leur route |

Les appels du worker à son propre Chrome headless (`SP_CHECKERS_BROWSER_CDP_URL`) ne passent
jamais par le proxy, quoi qu'en dise `NO_PROXY`.

## Contrôles navigateur {#browser-checks}

Chrome ne peut pas prendre les identifiants du proxy depuis `--proxy-server` ni depuis
l'environnement, donc SolidPing le fait pour lui : il fournit à Chrome le proxy sans ses
identifiants (par contexte de navigateur sur un Chrome distant, sur la ligne de commande d'un
Chrome qu'il lance lui-même), transforme `NO_PROXY` en liste de contournement de Chrome, et répond
au `407 Proxy Authentication Required` du proxy avec les identifiants de l'URL. Ces identifiants
ne répondent qu'à un challenge du proxy configuré, jamais à l'authentification propre d'un site
web, et les identifiants Basic d'une page ne sont jamais envoyés au proxy.

Le proxy doit être joignable depuis le navigateur : avec un conteneur sidecar `browser`, utilisez
une adresse que le sidecar peut résoudre (pas `localhost`).

Une navigation qui échoue avant toute réponse explique pourquoi, par exemple :

- `could not connect to the HTTP proxy (proxy.acme.com:3128)`
- `the HTTP proxy refused its credentials (proxy proxy.acme.com:3128)`
- `could not connect to acme.com through the HTTP proxy proxy.acme.com:3128`
- `no response from acme.com before the timeout, the connection was never established`
