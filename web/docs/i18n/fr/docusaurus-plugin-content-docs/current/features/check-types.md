---
sidebar_position: 1
title: Types de contrôles
---

# Types de contrôles

SolidPing prend en charge **50 types de contrôles** répartis en plusieurs catégories pour
surveiller vos services. Chaque type de contrôle dispose d'options de configuration et de
capacités de validation spécifiques.

<!--
  Keep this number equal to the number of `###` sections above "Common Options"
  on this page. `GET /api/v1/check-types` returns 42; the extra one is `sleep`
  ("Sleep for a fixed duration (synthetic/testing)"), which is a testing type
  rather than a monitoring capability and is deliberately not documented here.
  So: API count minus the synthetic types = the number in the sentence above.
  It drifted to 39 while every section below stayed correct, and the marketing
  site was left looking as though it were inflating a number it had right.
-->

Pour transmettre à quelqu'un un lien qui ouvre le formulaire de création avec un contrôle
déjà pré-rempli, voir
[Partager des liens de contrôle pré-remplis](../guides/prefill-check-links.md).

## Contrôles réseau {#network-checks}

### HTTP/HTTPS {#httphttps}

Surveillez des services web, des API et des sites web.

**Format d'URL :**
```
http://example.com/path
https://api.example.com/health
```

| Option | Description | Exemple |
|--------|-------------|---------|
| URL | L'endpoint à vérifier | `https://api.example.com/health` |
| Méthode | Méthode HTTP, `GET` par défaut | `GET`, `POST`, `PUT`, `PATCH`, `DELETE`, `HEAD`, `OPTIONS`, `QUERY` |
| Timeout | Délai d'expiration de la requête | `30s` |
| Statut attendu | Code de statut attendu. Tout 2xx si non défini (`2XX`) | `200`, `2XX` (joker) |
| Version HTTP | Protocole sur lequel la cible doit répondre (`httpVersion`) : `1.1` (défaut), `2` ou `3`. Voir **Protocole** ci-dessous | `2` |
| URL finale attendue | URL sur laquelle la chaîne de redirections doit se terminer (`expectedFinalUrl`). Voir **Redirections** ci-dessous | `https://www.acme.com/` |
| Réutilisation des connexions | Garder la connexion ouverte entre les sondes (`reuseConnections`). Voir **Réutilisation des connexions** ci-dessous | `true` |
| En-têtes | En-têtes de requête personnalisés | `Authorization: Bearer token` |
| Corps | Corps de la requête, envoyé avec n'importe quelle méthode | `{"key": "value"}` |
| Assertions de réponse | Assertions sur le corps de la réponse — voir [Assertions de réponse](#response-assertions) ci-dessous | `bodyAssertions`, `json_path_assertions`, `body_expect` |
| Tunnel | Passer par un [contrôle tunnel](./tunnels.md) : un bastion SSH ou un proxy SOCKS5, éventuellement chaînés | Un contrôle `ssh` avec `expected_fingerprint` défini, ou un contrôle `socks5` |
| Basic Auth | Nom d'utilisateur et mot de passe — stockés chiffrés au repos | `user:password` |
| User-Agent personnalisé | Remplacer le user-agent par défaut | `SolidPing/1.0` |
| Valeurs générées | Une valeur fraîche par exécution dans l'URL, un en-tête ou le corps, pour contourner un cache CDN. Voir [Valeurs générées](./config-as-code.md#generated-values) | `?cb=${var:timestamp}` |

**Correspondance des codes de statut :**
- Correspondance exacte : `200`, `201`, `404`
- Joker : `2XX` (tout statut 2xx), `5XX` (tout statut 5xx)
- Non défini : toute réponse 2xx

**Méthode QUERY :** `QUERY` est envoyée avec le corps de la requête attaché, exactement comme
`POST`, et est traitée comme `POST` pour les redirections (un 307/308 renvoie la méthode et
le corps ; 301/302/303 se comportent comme pour toute autre méthode non `GET`/`HEAD`).

**Protocole :** par défaut les contrôles parlent HTTP/1.1, même quand la cible offre HTTP/2. Une sonde qui expire ferme sa connexion, pour que la
sonde suivante en ouvre une neuve au lieu d'attendre sur une connexion bloquée jusqu'à ce que
le système d'exploitation y renonce (jusqu'à ~15 minutes). Chaque sonde ouvre une connexion
neuve et la referme ensuite, pour que chaque résultat inclue le temps DNS, de connexion et TLS
quelle que soit la période du contrôle (voir [Décomposition du timing](#http-timing)).

**Réutilisation des connexions :** avec `reuseConnections: true`, un contrôle garde sa
connexion ouverte entre les sondes, comme un navigateur ou `curl` avec plusieurs URLs. Son
temps de réponse mesure alors la requête elle-même (surtout le temps jusqu'au premier octet),
pas une résolution DNS, une connexion TCP et une négociation TLS à chaque sonde, ce qui peut
le tripler sur une cible lointaine. Laissez-le désactivé quand c'est le temps d'établissement
que vous voulez observer.

- Chaque sonde résout toujours l'hôte. Quand la résolution échoue, ou que l'adresse de la
  connexion ouverte n'est plus dans la réponse, la connexion est abandonnée et la sonde en
  ouvre une neuve, pour qu'un enregistrement DNS cassé ou un basculement se voie à la sonde
  suivante.
- Une connexion est remplacée au moins toutes les 10 minutes, pour que la négociation TLS et
  le certificat restent vérifiés régulièrement, et après toute sonde non réussie (erreur,
  timeout, assertion en échec).
- Chaque contrôle a sa propre connexion, jamais partagée avec un autre contrôle.
- Cela fonctionne en HTTP/1.1, HTTP/2 (avec pings de santé) et HTTP/3. Les sauts de
  redirection ouvrent et ferment toujours leur propre connexion.
- Seuls `GET` et `HEAD` peuvent réutiliser une connexion : quand un serveur ferme une
  connexion inactive, un `GET` est retenté sur une nouvelle, un `POST` échouerait. C'est
  refusé avec `unix_socket` et un tunnel SSH, et la période du contrôle doit être de 90
  secondes ou moins : une connexion inactive est fermée après 90 secondes, donc une période
  plus longue n'aurait rien à réutiliser.
- Chaque worker garde sa propre connexion, donc un contrôle tournant à tour de rôle depuis
  plusieurs workers réutilise moins.
- La première sonde après un redémarrage, un changement de configuration ou une connexion
  abandonnée ouvre une connexion comme d'habitude.

**Redirections :** les redirections sont suivies par défaut (`followRedirects`, jusqu'à 10 sauts). Mettez `false` pour asserter sur la première réponse à la place. `redirectHostPolicy: same-host` fait échouer le contrôle quand un saut quitte l'hôte du saut précédent. Chaque saut suivi est listé dans la sortie `redirect_chain`. Les `secretHeaders` ne sont envoyés qu'à l'hôte propre de l'URL : un saut vers un autre hôte les abandonne, et leurs noms (jamais les valeurs) apparaissent dans `redirect_dropped_secret_headers`. Une entrée `headers` ordinaire contenant une référence `${param:…}` ou `${env:…}` (`X-Api-Key: ${param:api-key}`) est traitée de la même façon : sur un saut vers une autre origine, un en-tête dont la valeur contient la valeur résolue est abandonné et listé là aussi. Un saut vers une autre origine (autre hôte ou port, ou une régression https → http) ne transporte jamais `Referer`, qui répéterait l'URL précédente et sa chaîne de requête. Un 307 ou 308 qui renverrait le `body` de la requête n'est suivi que dans la même origine : vers une autre origine le contrôle s'arrête à la réponse de redirection et rapporte `redirect_body_withheld: true`.

**Socket Unix :** définissez `unix_socket` (ou utilisez l'URL `http+unix:///run/app/app.sock:/health`) pour envoyer la requête via un [socket Unix](#unix-sockets) local, comme `curl --unix-socket /run/app/app.sock http://localhost/health`. L'`url` reste requise : son chemin et sa requête sont la requête, et son hôte est l'en-tête `Host`. Toute assertion s'applique sans changement. Seules les redirections restant sur l'hôte de l'`url` sont suivies. Les URLs `https`, une version d'IP, un `httpVersion` autre que 1.1 et les tunnels SSH sont refusés.

`expectedFinalUrl` aserte là où la chaîne se termine, pour que `http://acme.com` redirigeant vers une page de connexion ou de parking ne se lise plus comme disponible. La correspondance est exacte après normalisation : le schéma et l'hôte sont mis en minuscules, `:80` (http) et `:443` (https) sont retirés, un chemin vide devient `/`, et le fragment est ignoré. Le chemin et la requête sont comparés tels qu'envoyés (`/x` et `/x/` diffèrent, donc `?a=1&b=2` et `?b=2&a=1` aussi). C'est vérifié avant les assertions sur le corps. En cas d'écart, l'erreur se lit `expected final URL "...", got "..."` et l'URL brute de la dernière requête est dans `final_url`. Cela ne peut pas être combiné avec `followRedirects: false`, ni avec `redirectHostPolicy: same-host` et un hôte différent.

Définissez `httpVersion` pour vérifier que la cible parle toujours un protocole plus récent, par
exemple après un changement de CDN, d'ingress ou de proxy :

| `httpVersion` | Ce que fait la sonde |
|---|---|
| `1.1` (défaut, omis) | HTTP/1.1, connexions en pool, comme ci-dessus |
| `2` | HTTP/2 uniquement : `h2` sur TLS pour `https://`, `h2c` avec connaissance préalable pour `http://` |
| `3` | HTTP/3 sur QUIC (UDP). Pas de repli TCP : un chemin UDP bloqué fait échouer le contrôle |

Si le serveur répond sur une autre version, ou refuse celle qui est forcée à la
négociation, le contrôle tombe avec `expected HTTP/2, got HTTP/1.1` (ou
similaire). Les sondes HTTP/2 et HTTP/3 ouvrent une connexion neuve à chaque fois et la
referment ensuite. `httpVersion: "3"` est rejeté sur un contrôle qui utilise un
[tunnel](./tunnels.md) : le tunnel ne transporte que du TCP.

Chaque résultat ayant obtenu une réponse enregistre le protocole négocié sous
`http_protocol` (`HTTP/1.1`, `HTTP/2.0`, `HTTP/3.0`), disponible ou indisponible, et l'en-tête
`Alt-Svc` de la réponse sous `alt_svc` quand le serveur en envoie un. Cela montre si HTTP/3
est annoncé avant de le forcer.

```yaml
type: http
url: https://www.acme.com/
httpVersion: "2"
```

**Copy as cURL :** le menu d'actions supplémentaires du contrôle et la carte de détails
d'échec d'un incident comportent une action **Copy as cURL**. Elle construit une commande
`curl` qui rejoue la sonde : méthode, URL, en-têtes, corps, redirections, vérification TLS,
version HTTP et timeout. Les secrets ne sont jamais inclus : Basic Auth devient
`$SOLIDPING_BASIC_AUTH` (exportez-le comme `user:pass`), et les en-têtes secrets sont
remplacés par un commentaire, ajoutez-les donc vous-même avec `-H`. Les références
`${param:...}` et `${env:...}` restent littérales et doivent être remplacées avant
l'exécution. Le User-Agent SolidPing par défaut n'est pas reproduit.

**Stockage de Basic Auth :** vous saisissez toujours un nom d'utilisateur et un mot de passe
dans le formulaire, mais la paire est stockée comme un unique identifiant chiffré (une clé de
configuration réservée `basicAuth`) — les deux moitiés sont protégées, pas seulement le mot de
passe. Le tableau de bord ne récupère jamais l'identifiant : un identifiant existant s'affiche
comme
`•••• (encrypted — enter new values to replace)`, et modifier autre chose sur le contrôle le
laisse (avec tout en-tête secret) intact. Pour le changer, ressaisissez **les deux** champs ;
pour le retirer, videz les deux et enregistrez. Les contrôles écrits avant ce changement
continuent de fonctionner et basculent dans la nouvelle forme à leur prochain
enregistrement.

**Exemples :**

```yaml
# Basic health check
url: https://api.example.com/health
method: GET
expected_status: 200
timeout: 10s

# API with authentication
url: https://api.example.com/v1/users
method: GET
headers:
  Authorization: Bearer your-token
  Accept: application/json
expected_status: 200
body_expect: '"users":'

# POST request
url: https://api.example.com/webhook
method: POST
headers:
  Content-Type: application/json
body: '{"test": true}'
expected_status: 200

# ASP.NET Core health endpoint — a bare word as text/plain
url: https://api.acme.com/health
method: GET
expected_status_codes: ["2XX"]
bodyAssertions:
  type: assertion
  operator: eq
  value: Healthy
  ignoreCase: true
```

#### Assertions de réponse {#response-assertions}

Un contrôle qui ne regarde que le code de statut rapporte un service **dégradé** comme
disponible : quantité d'endpoints de santé répondent `200` tout en vous disant, dans le corps,
qu'ils ne vont pas bien. Trois familles d'assertions couvrent cela, et elles peuvent être
combinées sur un même contrôle — toutes doivent passer pour que le contrôle soit disponible.

##### Assertions sur le corps (`bodyAssertions`) {#body-assertions-bodyassertions}

Traite le corps de la réponse comme du texte brut. C'est celle à employer sur un endpoint
`text/plain`, et la seule qui fasse de l'égalité **exacte**.

```yaml
url: https://api.acme.com/DictionaryApi/health
expected_status_codes: ["2XX"]
bodyAssertions:
  type: assertion
  operator: eq
  value: Healthy
  ignoreCase: true
```

| Champ | Description |
|---|---|
| `type` | `assertion` pour un test unique, ou `and` / `or` pour un groupe avec `children` |
| `operator` | `eq`, `neq`, `contains`, `not_contains`, `regex` |
| `value` | À quoi comparer le corps |
| `ignoreCase` | `true` compare sans tenir compte de la casse (et replie la regex) |

**Espaces :** `eq` et `neq` comparent le corps après suppression des espaces de début et de
fin, donc un endpoint renvoyant `"Healthy
"` correspond toujours à `eq: Healthy`. `contains`, `not_contains` et `regex` voient le corps
exactement tel qu'il est arrivé.

`exists`, `not_exists` et les comparaisons numériques sont rejetés ici : un corps brut existe
toujours, donc les accepter construirait une assertion qui ne peut jamais échouer.

Les groupes s'imbriquent, donc « sain ou dégradé, mais ne contenant jamais une pile
d'exception » s'écrit :

```yaml
bodyAssertions:
  type: and
  children:
    - type: or
      children:
        - { type: assertion, operator: eq, value: Healthy, ignoreCase: true }
        - { type: assertion, operator: eq, value: Degraded, ignoreCase: true }
    - { type: assertion, operator: not_contains, value: "at System." }
```

##### Assertions JSONPath (`json_path_assertions`) {#jsonpath-assertions-json_path_assertions}

Analyse le corps comme JSON et teste une valeur extraite avec une expression
[JSONPath](https://goessner.net/articles/JsonPath/). Même forme de nœud, plus un `path`, et
avec la liste complète d'opérateurs : `eq`, `neq`, `gt`,
`gte`, `lt`, `lte`, `contains`, `not_contains`, `regex`, `exists`,
`not_exists`. `ignoreCase` s'applique aux opérateurs textuels.

```yaml
url: https://status.acme.com/api/v2/status.json
expected_status_codes: ["2XX"]
json_path_assertions:
  type: and
  children:
    - { type: assertion, path: "$.status.indicator", operator: eq, value: none }
    - { type: assertion, path: "$.uptime", operator: gt, value: "0" }
```

Un corps qui n'est pas du JSON valide fait échouer le contrôle au lieu d'être ignoré.

##### Assertions d'en-têtes (`headerAssertions`) {#header-assertions-headerassertions}

Le même arbre d'assertions, testé contre les en-têtes de la réponse. Le `path` d'une feuille
est le nom de l'en-tête, comparé sans tenir compte de la casse. Aucun corps n'est lu.

| Opérateur | Passe quand | En-tête absent |
|---|---|---|
| `eq`, `contains`, `regex` | n'importe quelle ligne d'en-tête correspond | échoue (`header not found`) |
| `neq`, `not_contains` | aucune ligne d'en-tête ne correspond | passe |
| `exists` | l'en-tête est envoyé | échoue |
| `not_exists` | l'en-tête n'est pas envoyé | passe |

- `exists` et `not_exists` ne prennent pas de `value`. Les opérateurs numériques sont
  rejetés.
- Un en-tête répété (deux lignes `X-Acme`) est testé ligne par ligne, jamais découpé sur les
  virgules.
- `ignoreCase` s'applique à `eq`, `neq`, `contains`, `not_contains` et `regex`.
- La valeur réelle rapportée joint les lignes avec `, `. Pour les en-têtes sensibles
  (`Set-Cookie`, `Authorization`, noms contenant token, key ou secret), c'est `[redacted]`,
  mais la comparaison utilise toujours la valeur réelle.
- Elle s'exécute après `headers_pattern`. Les deux peuvent être définis sur un même contrôle.

```yaml
url: https://www.acme.com
headerAssertions:
  type: and
  children:
    - { type: assertion, path: X-Powered-By, operator: not_exists }
    - { type: assertion, path: Cache-Control, operator: not_contains, value: no-store }
    - { type: assertion, path: Content-Type, operator: eq, value: application/json, ignoreCase: true }
```

##### Les matchers à plat {#the-flat-matchers}

Plus anciens, plus simples, et toujours pris en charge. Ce sont eux sur lesquels les
importateurs font correspondre les conditions étrangères, donc ils ne vont nulle part.

| Clé | Signification |
|---|---|
| `body_expect` | Sous-chaîne qui doit apparaître dans le corps |
| `body_reject` | Sous-chaîne qui ne doit **pas** apparaître |
| `body_pattern` | Regex [RE2](https://github.com/google/re2/wiki/Syntax) que le corps doit correspondre |
| `body_pattern_reject` | Regex RE2 que le corps ne doit **pas** correspondre |
| `headers_pattern` | Table de nom d'en-tête de réponse vers une regex RE2 ; chacune doit correspondre. Pour absent, not-contains ou insensible à la casse, utilisez [`headerAssertions`](#header-assertions-headerassertions) |

`body_expect` est une correspondance de **sous-chaîne**, c'est pourquoi `bodyAssertions`
existe : `body_expect: HEALTHY` correspond aussi à un corps `UNHEALTHY`, et rapporte un
service mort comme disponible.

#### Décomposition du timing {#http-timing}

Chaque résultat HTTP enregistre où est passé son temps, en millisecondes flottantes dans les
métriques du résultat. Une phase qui n'a pas eu lieu n'écrit pas de clé (jamais `0`).

| Métrique | Signification | Absente quand |
|---|---|---|
| `dns_time_ms` | Résolution du nom | L'hôte est un littéral IP, le contrôle est tunnélique, ou le transport ne le rapporte pas |
| `connect_time_ms` | Connexion TCP (les courses Happy Eyeballs comptent comme temps mural) | La connexion n'a jamais abouti |
| `tls_time_ms` | Négociation TLS | L'URL est en `http://` ou la négociation a échoué |
| `ttfb_time_ms` | Requête écrite jusqu'au premier octet de réponse, le temps du serveur vu par le client | Aucun octet de réponse n'est arrivé (timeout) |
| `download_time_ms` | Fin des en-têtes à fin de lecture du corps | La sonde ne lit pas le corps (aucune assertion de corps, aucune capture d'échec) |
| `redirect_time_ms` | Début de la sonde au début du dernier saut | Aucune redirection suivie |
| `connection_reused` | `1` quand la sonde a emprunté une connexion ouverte par une sonde antérieure (donc pas de `connect_time_ms` ni `tls_time_ms`), `0` quand elle en a ouvert une | Le contrôle ne définit pas `reuseConnections` |

- Après une redirection, DNS, connexion, TLS, TTFB et téléchargement décrivent le **dernier
  saut**. `redirect_time_ms` couvre les sauts antérieurs. La durée du résultat reste le total
  de tous les sauts.
- La durée du résultat (temps de réponse) s'arrête à l'arrivée des en-têtes, donc
  `download_time_ms` se situe en dehors.
- Comme chaque sonde ouvre une connexion neuve, un contrôle tournant plus souvent que toutes
  les 90 secondes inclut désormais le temps de connexion et TLS dans son temps de réponse.
  Cela coûte une négociation par sonde sur la cible. `reuseConnections` (voir
  **Réutilisation des connexions** ci-dessus) change cela : une sonde sur une connexion
  réutilisée n'a pas de phase de connexion ni TLS, et sa phase DNS est la résolution qu'elle
  exécute pour vérifier l'adresse de la connexion. Le graphique n'affiche alors ces phases
  que pour les sondes qui ont ouvert une connexion.
- `httpVersion: "3"` ne rapporte que les phases que le transport QUIC trace, donc certaines
  clés peuvent manquer.
- Les health checks n'enregistrent pas ces métriques.

La page de résultat les montre sous forme d'une carte Timing, et la page du contrôle propose
une vue graphique Timing avec les moyennes par compartiment.

### TCP {#tcp}

Surveillez des services TCP comme des bases de données, des files de messages et des services
personnalisés.

**Format d'URL :**
```
tcp://hostname:port
tcps://hostname:port  # With TLS
```

| Option | Description | Exemple |
|--------|-------------|---------|
| Hôte | Nom d'hôte cible | `db.example.com` |
| Port | Port cible | `5432` |
| TLS | Activer TLS/SSL | `true` / `false` |
| Timeout | Budget de temps pour **toute** la transaction : connexion, TLS, envoi et attente de la réponse | `10s` |
| `send_data` | Charge utile à envoyer une fois connecté (après la négociation TLS pour `tcps`) | `PING\r\n` |
| `send_encoding` | Comment `send_data` devient des octets : `text` (défaut), `escaped`, `hex` | `escaped` |
| `expect_data` | Sous-chaîne que la réponse doit contenir | `+PONG` |
| `expect_encoding` | Comment `expect_data` devient des octets : `text` (défaut), `escaped`, `hex` | `hex` |
| `expect_pattern` | Regex [RE2](https://github.com/google/re2/wiki/Syntax) que la réponse doit correspondre | `^220 .* ESMTP` |
| Tunnel | Passer par un [contrôle tunnel](./tunnels.md) (bastion SSH ou proxy SOCKS5) — le nom d'hôte est résolu de l'autre côté | Un contrôle `ssh` avec `expected_fingerprint` défini, ou un contrôle `socks5` |
| `socket` | Se connecter à un [socket Unix](#unix-sockets) local au lieu d'un hôte et port (ou `unix:///run/app/app.sock` comme URL). Pas avec `host`, `port` ni TLS | `/run/app/app.sock` |

### UDP {#udp}

Vérifiez un service UDP en lui envoyant quelque chose et en asertant la réponse.

**Format d'URL :**
```
udp://hostname:port
```

| Option | Description | Exemple |
|--------|-------------|---------|
| Hôte | Nom d'hôte cible | `dns.example.com` |
| Port | Port cible | `53` |
| Timeout | Budget de temps pour **toute** la transaction : connexion, envoi et attente de la réponse | `10s` |
| `send_data` | Datagramme à envoyer | `5350 0100 0001 ...` |
| `send_encoding` | Comment `send_data` devient des octets : `text` (défaut), `escaped`, `hex` | `hex` |
| `expect_data` | Sous-chaîne que la réponse doit contenir | `53508180` |
| `expect_encoding` | Comment `expect_data` devient des octets : `text` (défaut), `escaped`, `hex` | `hex` |
| `expect_pattern` | Regex [RE2](https://github.com/google/re2/wiki/Syntax) que la réponse doit correspondre | `^[\x1c\x24]` |

:::caution Un contrôle UDP sans attente ne prouve presque rien
UDP n'a pas de poignée de main. Un datagramme envoyé dans le vide réussit qu'on écoute ou non,
donc un contrôle UDP **sans** `expect_data` ni
`expect_pattern` ne peut échouer que sur un ICMP port-unreachable. Définissez toujours une
attente.
:::

### Envoyer une charge utile et attendre une réponse {#send-and-expect}

Compléter une poignée de main TCP prouve qu'un pare-feu transmet le port, pas que le service
derrière fonctionne. Les contrôles `tcp` et `udp` peuvent envoyer une charge utile et exiger
une réponse — ce qui prouve réellement que le service est vivant.

**Redis sur TCP** — envoyez `PING`, exigez `+PONG` :

```yaml
host: redis.example.com
port: 6379
send_data: 'PING\r\n'
send_encoding: escaped
expect_pattern: '^\+PONG'
```

**DNS sur UDP** — envoyez une vraie requête pour `example.com A` et exigez une réponse
portant le même identifiant de transaction, avec `RCODE 0` :

```yaml
host: 8.8.8.8
port: 53
send_encoding: hex
send_data: "5350 0100 0001 0000 0000 0000 07 6578616d706c65 03 636f6d 00 0001 0001"
expect_encoding: hex
expect_data: "53508180"
```

Comportement :

- **Encodages.** `text` envoie la chaîne octet pour octet (le défaut, pour que rien de stocké
  avant l'existence des encodages ne change de sens). `escaped` décode les échappements de
  style C `\r`, `\n`, `\t`, `\0`, `\\` et `\xNN` — la seule façon d'exprimer un CRLF dans un
  champ de formulaire. `hex` décode les chiffres hexadécimaux, espaces ignorés.
- **Les deux attentes s'appliquent.** `expect_data` et `expect_pattern` peuvent tous deux
  être définis ; la réponse doit satisfaire les deux.
- **La réponse est lue jusqu'à correspondance**, pas une seule fois. Une bannière coupée sur
  deux segments, ou une réponse qui arrive après un salut, correspond — avec un plafond de
  4 Ko sur la réponse. La correspondance porte sur tout le tampon ; le champ de sortie
  `received_data` est plafonné à 1 Ko et rendu avec des échappements `\xNN` quand la réponse
  n'est pas du UTF-8 valide.
- **Le silence est un `Timeout`**, pas un `Down` : un port qui accepte une connexion puis ne
  dit rien est un échec distinct, rapporté comme
  `no matching reply within 10s (0 bytes received)`.
- Une charge utile **sans** attente garde son ancien sens : la réponse est lue une fois à des
  fins de diagnostic et le silence n'est pas un échec.
- Un **octet brut au-dessus de `0x7F`** n'est pas du UTF-8 valide et ne peut pas s'écrire
  `\xNN` dans `expect_pattern` — asertez-le plutôt avec un `expect_data` hexadécimal.

### ICMP (Ping) {#icmp-ping}

Vérifiez la disponibilité d'un hôte avec des requêtes echo ICMP.

**Format d'URL :**
```
ping://hostname
icmp://hostname
```

| Option | Description | Défaut |
|--------|-------------|---------|
| Hôte | Nom d'hôte ou IP cible | - |
| Nombre | Nombre de paquets (1 à 600). Le contrôle est disponible dès qu'au moins une réponse arrive, sauf si une limite ci-dessous est définie | `1` |
| Intervalle | Temps entre les paquets (10 ms à 60 s) | `1s` |
| Timeout | Combien de temps attendre la réponse de chaque paquet (jusqu'à 30 s) | `5s` |
| Taille des paquets (`packet_size`) | Charge utile echo en octets (0 à 65507). `0` envoie 56 octets, comme `ping` | `56` |
| TTL (`ttl`) | Nombre maximal de sauts (1 à 255). Un paquet à court de sauts compte comme perdu, et l'erreur nomme le routeur qui l'a abandonné (sur des sockets Linux non privilégiés, c'est un simple paquet perdu) | Défaut de l'OS |
| Perte maximale (`max_packet_loss_percent`) | Perte tolérée maximale, 0 à 100. Une rafale perdant davantage est **indisponible**. `0` signifie que toute perte est indisponible. Demande un `count` de 10 ou plus pour être significatif : avec 1 paquet, la perte est de 0 % ou 100 % | aucune |
| Aller-retour moyen maximal (`max_avg_rtt_ms`) | Aller-retour moyen toléré maximal en ms (au-dessus de 0, jusqu'à 30000). Une rafale dépassant cette moyenne est **indisponible** | aucune |

Les deux limites sont strictes (une valeur égale à la limite est disponible) et ne
s'appliquent que si au moins une réponse est revenue ; la perte totale est toujours
indisponible. Quand une limite est dépassée, la raison d'échec dit laquelle, par exemple
`packet loss 40% > 20%`. Pour un signal plus doux, notification seule, sur la latence,
utilisez `slow_threshold_ms`.

:::note Permissions
Les contrôles ICMP peuvent exiger des permissions élevées sur certains systèmes. L'image
Docker officielle n'a besoin d'aucune option : elle ouvre un socket non privilégié quand l'hôte
le permet, et sinon son binaire active sa propre capacité de fichier `CAP_NET_RAW` au démarrage.
Voir [ci-dessous](#icmp) les deux cas où elle ne le peut pas.
:::

#### Workers qui ne peuvent pas ouvrir un socket ICMP {#icmp}

Un worker ouvre un socket ICMP datagramme non privilégié (son groupe doit être dans
`net.ipv4.ping_group_range`) ou un socket brut (il faut `CAP_NET_RAW`). Au démarrage, il sonde
les deux et rapporte une capacité `icmp`. Une région dont tous les workers ne rapportent pas
`icmp` est sautée par le placement automatique, le formulaire du contrôle avertit quand vous
épinglez une telle région, et un worker qui ne peut pas pinger ne prend pas de tâches ICMP.
Si un contrôle échoue malgré tout avec `this worker cannot open an ICMP socket`, autorisez les
sockets de ping non privilégiés avec `--sysctl net.ipv4.ping_group_range="0 2147483647"`
(Docker ; `sysctls` dans Compose et Kubernetes). L'image officielle ne perd ICMP que lorsque
`NET_RAW` est retiré (`--cap-drop=ALL`, pods restreints) ou que l'élévation de privilèges est
bloquée (`--security-opt no-new-privileges`, `allowPrivilegeEscalation: false`), car les deux
désactivent la capacité de fichier du binaire ; le sysctl couvre les deux cas. Accorder
`NET_RAW` seul n'aide pas un conteneur non root. Sur fly.io, exécutez l'agent en root (voir
`deploy/fly/README.md`).

### DNS {#dns}

Vérifiez la résolution DNS et les valeurs des enregistrements.

**Format d'URL :**
```
dns://resolver/domain?type=A
dns://8.8.8.8/example.com?type=MX
```

| Option | Description | Exemple |
|--------|-------------|---------|
| Résolveur | Serveur DNS à interroger | `8.8.8.8`, `1.1.1.1` |
| Domaine | Domaine à résoudre | `example.com` |
| Type | Type d'enregistrement | `A`, `AAAA`, `MX`, `TXT`, `CNAME`, `NS`, `SOA`, `CAA` |
| Attendu | Valeurs attendues | `93.184.216.34` |
| Détection de changements (`detect_changes`) | Signaler tout enregistrement ajouté ou retiré depuis une référence capturée | `true` |
| Sur changement (`on_change`) | Statut quand les enregistrements ont changé : `down` (défaut) ou `warning` | `warning` |

**Détection de changements.** Avec `detect_changes: true`, la première exécution réussie de
chaque région stocke sa réponse dans `baseline` (région vers valeurs). Chaque exécution
suivante compare la réponse complète avec elle, et toute valeur ajoutée ou retirée est
signalée sur la page du contrôle et dans la sortie `changes` du résultat. Les valeurs sont
comparées en minuscules, sans point final, dédupliquées et triées (TXT garde sa casse). Chaque
région a sa propre référence, car les réponses GeoDNS diffèrent selon la région.

Le contrôle revient disponible quand les anciens enregistrements reviennent. Pour accepter de
nouveaux enregistrements, cliquez sur **Accept current records** sur la page du contrôle, ou
faites un PATCH du contrôle avec `baseline: {}` : chaque région s'exécute immédiatement et
capture la réponse courante. Un PATCH ou un `sp apply` qui omet `baseline` conserve celui
stocké.

Surveiller les enregistrements `NS` est la configuration la plus utile : une délégation
changée est le signe classique d'un domaine détourné ou expiré. Les enregistrements `A` et
`AAAA` derrière un répartiteur de charge ou un CDN tournent, donc utilisez
`on_change: warning` pour eux.

### WebSocket {#websocket}

Surveillez la disponibilité d'endpoints WebSocket.

**Format d'URL :**
```
ws://hostname/path
wss://hostname/path  # With TLS
```

| Option | Description | Exemple |
|--------|-------------|---------|
| URL | Endpoint WebSocket | `wss://api.example.com/ws` |
| Timeout | Délai d'expiration de connexion | `10s` |

**Redirections :** une poignée de main redirigée est suivie jusqu'à 10 sauts ; une boucle fait
échouer le contrôle au lieu d'aller jusqu'au timeout. Un saut vers une autre origine (autre
hôte ou port, ou une régression `wss` → `ws`) ne transporte aucun des en-têtes configurés, ni
`Authorization`, `Proxy-Authorization`, `Cookie` ou `Referer`. Les noms (jamais les valeurs)
des en-têtes retenus sont listés dans la sortie `redirect_dropped_secret_headers`.

### RDP (Bureau à distance) {#rdp-remote-desktop}

Surveillez des serveurs Remote Desktop Protocol. Contrairement à une simple sonde de port
TCP/3389, ce vérificateur effectue la **poignée de main de négociation RDP pré-authentification**
(X.224 Connection Request/Confirm, MS-RDPBCGR) : une réponse valide prouve que l'écouteur RDP
(TermService, xrdp, …) a réellement analysé la requête — pas seulement qu'un pare-feu transmet
le port. La poignée de main ne requiert **aucun identifiant** et s'arrête avant toute
authentification.

Avec **nom d'utilisateur et mot de passe** définis, le contrôle va plus loin : il effectue une
**vraie connexion Windows interactive** — CredSSP/NLA, la séquence de connexion complète, une
attente de stabilisation jusqu'à ce que l'écran cesse de se dessiner, une capture d'écran
facultative, et une fin de session explicite (log off par défaut, ou déconnexion). Voir les
réserves ci-dessous ; ce mode est une connexion visible par l'utilisateur, pas une sonde.

| Option | Description | Défaut |
|--------|-------------|---------|
| Hôte | Nom d'hôte ou IP du serveur RDP | - (requis) |
| Port | Port TCP | `3389` |
| Timeout | Délai d'expiration du contrôle (max `30s` pré-auth, `90s` avec identifiants) | `5s` pré-auth, `45s` avec identifiants |
| Exiger NLA | Marquer **indisponible** sauf si le serveur sélectionne Network Level Authentication (CredSSP) — détecte un NLA désactivé silencieusement par une politique | désactivé |
| Avertissement certificat (jours) | Marquer **avertissement** quand le certificat du serveur expire dans au plus ce nombre de jours. `0` = désactivé | désactivé |
| Critique certificat (jours) | Marquer **indisponible** quand le certificat du serveur expire dans au plus ce nombre de jours. Doit être ≤ Avertissement certificat. `0` = désactivé | désactivé |
| Nom d'utilisateur / Mot de passe | Effectuer une connexion interactive authentifiée. Les deux doivent être définis ensemble | désactivé |
| Domaine | Domaine Windows pour la connexion (facultatif ; les comptes locaux le laissent vide) | désactivé |
| Capture d'écran | Capturer un PNG du bureau une fois la connexion stabilisée (exécutions authentifiées seulement) | désactivé |
| Fin de session | `logoff` (défaut) ou `disconnect` | `logoff` |

- **Verdict par défaut** = connexion TCP + un X.224 Connection Confirm valide. Un échec de
  négociation (`RDP_NEG_FAILURE`, p. ex. `HYBRID_REQUIRED_BY_SERVER`) ou une réponse non-RDP
  donne **indisponible**.
- Le **protocole de sécurité** négocié (`rdp`, `tls`, `nla`, `nla_ex`, `rdstls`) et les
  indicateurs de négociation du serveur sont rapportés dans la sortie du contrôle.
- Quand un protocole basé sur TLS est sélectionné, le vérificateur effectue une négociation
  TLS pour lire le **certificat du serveur** (sujet, émetteur, expiration, drapeau
  auto-signé). Les certificats RDP sont souvent auto-signés ou d'une CA interne, donc seule
  l'expiration de la feuille est inspectée — la chaîne n'est volontairement pas validée. Un
  certificat déjà expiré est toujours **indisponible**.
- Les **états d'échec authentifiés** portent des codes distincts dans la sortie du contrôle :
  `auth_rejected` (mauvais mot de passe, compte verrouillé, ou un domaine ayant désactivé
  NTLM), `logon_timed_out` (le bureau ne s'est jamais stabilisé dans le délai), et
  `session_disconnected` (le serveur a mis fin à la session — licences, politique, ou
  « another user is logged on »).
- Un **log off** ou une capture d'écran en échec après une connexion réussie est rapporté
  dans les détails de sortie mais ne rend jamais indisponible une exécution `up` : la
  connexion elle-même a réussi.
- Le contrôle exécute au plus **4 connexions RDP à la fois** par worker ; un worker saturé
  rapporte un timeout sur le contrôle tardif plutôt que d'empiler invisiblement.

#### Les exécutions authentifiées sont de vraies connexions Windows {#authenticated-runs-are-real-windows-logons}

:::warning
Chaque exécution authentifiée est une **vraie connexion Windows interactive** :

- elle charge un profil utilisateur et exécute les scripts de connexion / GPO ;
- elle peut consommer une licence d'accès client RDS ;
- sur un serveur à session unique (ou avec « restrict to one session per user »), elle peut
  **déconnecter un utilisateur réellement connecté** ;
- elle apparaît dans le journal d'événements Sécurité (4624/4634) à chaque exécution.

Donc : utilisez un compte de surveillance dédié, jamais le compte d'une personne, et gardez
l'intervalle long — la **période minimale est de 15 minutes** pour toute exécution
authentifiée, imposée par l'API.
L'authentification est NTLM via CredSSP uniquement ; Kerberos n'est pas pris en charge, donc
les domaines qui désactivent NTLM échoueront à NLA avec une erreur claire.
:::

:::note Accès réseau
Les hôtes RDP ne sont typiquement joignables que depuis l'intérieur d'un réseau — exécutez le
contrôle depuis un worker ayant un accès réseau à l'hôte. La poignée de main est
pré-authentification et se ferme proprement, donc elle génère des événements de connexion mais
aucun bruit d'échec d'authentification dans les journaux d'événements Windows.
:::

### VNC {#vnc}

Surveillez des serveurs VNC (le protocole RFB, RFC 6143). Contrairement à une simple sonde de
port TCP/5900, ce vérificateur lit la bannière `RFB xxx.yyy` du serveur, négocie une version
de protocole (3.3, 3.7 ou 3.8) et lit la liste des **méthodes d'authentification** offertes
par le serveur. Un serveur offrant **aucune authentification** (type de sécurité 1, « None »)
est marqué **indisponible** par défaut : un bureau VNC exposé auquel n'importe qui peut se
connecter est presque toujours une erreur.

Avec un **mot de passe** défini, le contrôle se connecte aussi avec la méthode la plus
forte que les deux côtés prennent en charge (voir [Méthodes d'authentification](#vnc-authentication-methods)),
lit la taille et le nom du bureau, et peut capturer une **capture d'écran** du bureau. La
connexion fixe toujours le drapeau *shared*, pour que le contrôle ne déconnecte jamais un
visualiseur déjà attaché au bureau.

| Option | Description | Défaut |
|--------|-------------|---------|
| Hôte | Nom d'hôte ou IP du serveur VNC | - (requis) |
| Port | Port TCP (l'affichage `:0` est `5900`, `:1` est `5901`, ...) | `5900` |
| Timeout | Délai d'expiration du contrôle (max `60s`) | `10s` |
| Nom d'utilisateur | Utilisé par VeNCrypt Plain et Apple Remote Desktop (au plus 63 octets). Nécessite un mot de passe | désactivé |
| Mot de passe | Mot de passe. L'authentification VNC n'utilise que les 8 premiers caractères ; VeNCrypt Plain et Apple Remote Desktop l'utilisent en entier. Stocké chiffré | désactivé |
| Vérifier le certificat TLS (`tlsVerify`) | VeNCrypt seulement : vérifier la chaîne de certificats et le nom d'hôte. Désactivé car les certificats VeNCrypt sont presque toujours auto-signés. Le certificat est rapporté dans les deux cas | désactivé |
| `warningDays` / `criticalDays` | Seuils d'expiration du certificat VeNCrypt (API seulement) : **avertissement** / **indisponible** quand il expire dans ce nombre de jours. Un certificat expiré est toujours indisponible | désactivé |
| Exiger l'authentification | Marquer **indisponible** quand le serveur offre le type de sécurité None | activé |
| Capture d'écran | Capturer un PNG du bureau après connexion (nécessite un mot de passe) | désactivé |

- **Sans mot de passe**, le verdict est la poignée de main : connexion TCP, bannière RFB
  valide et liste non vide de types de sécurité. Rien n'est authentifié.
- La sortie du contrôle liste `rfbVersion` (négociée), `serverRfbVersion` (annoncée),
  `securityTypes` (nom et numéro de chaque méthode offerte) et, après une connexion,
  `desktopName`, `width` et `height`. Timings : `connect_ms`, `handshake_ms`, `auth_ms`,
  `first_frame_ms`.
- Après une connexion, la sortie comporte aussi `securityType` (la méthode utilisée) et, pour
  VeNCrypt, `vencryptSubtype` plus le certificat : `certSubject`, `certIssuer`,
  `certExpiresAt`, `certSelfSigned` et la métrique `days_remaining`.
- Les **échecs** portent un `failure_code` stable dans la sortie : `CONNECTION_FAILED`,
  `NOT_RFB` (le port répond un autre protocole), `SERVER_REFUSED` (le serveur a envoyé une
  liste de méthodes vide et une raison), `NO_AUTH_OFFERED` (None offert alors que
  l'authentification est exigée), `AUTH_TYPE_UNSUPPORTED` (un mot de passe est défini mais
  aucune méthode offerte n'est utilisable, par exemple seulement RealVNC RA2, Apple Remote
  Desktop sans nom d'utilisateur, ou VeNCrypt avec seulement des sous-types TLS anonymes ; la
  liste offerte est dans le message), `TLS_FAILED` (la négociation TLS VeNCrypt a échoué, ou
  le certificat n'a pas été vérifié avec `tlsVerify` activé), `CERT_EXPIRY` (le certificat
  VeNCrypt est expiré ou dans un seuil), `AUTH_FAILED` (mauvais mot de passe, avec la raison
  du serveur), `TOO_MANY_ATTEMPTS` (le verrouillage anti-force brute du serveur), `NO_FRAME`
  (une capture d'écran configurée n'est jamais arrivée) et `PROTOCOL_ERROR`.
- Il n'y a pas de période minimale spéciale : se connecter à une console VNC n'a pas d'effets
  de bord de connexion.

#### Méthodes d'authentification {#vnc-authentication-methods}

Le contrôle choisit la première méthode dans cet ordre que le serveur offre et que les
identifiants configurés peuvent satisfaire :

| Méthode | Type RFB | Nécessite | Serveurs typiques | Prise en charge |
|--------|----------|-------|-----------------|-----------|
| VeNCrypt `X509Plain` | 19 / 262 | nom d'utilisateur + mot de passe | TigerVNC, libvirt/QEMU avec un certificat | oui |
| VeNCrypt `X509Vnc` | 19 / 261 | mot de passe | TigerVNC, libvirt/QEMU | oui |
| VeNCrypt `X509None` | 19 / 260 | mot de passe défini, **Exiger l'authentification** désactivé | libvirt/QEMU | oui |
| Apple Remote Desktop | 30 | nom d'utilisateur + mot de passe | Partage d'écran macOS | oui |
| VNC Authentication | 2 | mot de passe | presque tous les serveurs | oui |
| None | 1 | **Exiger l'authentification** désactivé | | oui |
| VeNCrypt `TLSNone` / `TLSVnc` / `TLSPlain` | 19 / 257-259 | | TigerVNC sans certificat | non : TLS Diffie-Hellman anonyme, que Go n'implémente pas |
| RealVNC RA2 / RA2ne | 5 / 6 | | RealVNC Server | non : propriétaire |

Si VeNCrypt est offert mais qu'aucun de ses sous-types n'est utilisable (par exemple
`X509Plain` sans nom d'utilisateur, ou seulement `TLS*`), le contrôle se reconnecte et utilise
la méthode suivante offerte par le serveur, comme l'authentification VNC. Beaucoup de serveurs
verrouillent après des mots de passe erronés répétés, donc corrigez vite un mot de passe en
échec.

:::note Accès réseau
Les hôtes VNC ne sont typiquement joignables que depuis l'intérieur d'un réseau. Exécutez le
contrôle depuis un worker ayant un accès réseau à l'hôte, ou via un
[tunnel](./tunnels.md).
:::

### Exploration de site web {#website-crawl}

Explorez un site web entier à la recherche de **liens cassés**, de **contenu mixte** et
d'**erreurs de sitemap**. Une exploration est une longue tâche (des centaines de pages), donc
elle s'exécute comme une série de courts tronçons : chaque tronçon récupère jusqu'à 20 URLs en
environ 10 secondes, sauvegarde sa progression et rend son exécutant. Une exploration ne bloque
jamais vos autres contrôles, et un redémarrage de worker la reprend depuis le dernier tronçon
sauvegardé.

| Option | Description | Défaut |
|--------|-------------|---------|
| URL | Page de départ. Son hôte est le site exploré (`www` et l'apex sont des hôtes différents) | - (requis) |
| Pages max (`maxPages`) | URLs internes récupérées par exécution, entre 1 et 2000 | `200` |
| Vérifier les liens externes (`checkExternalLinks`) | Un `HEAD` sur chaque lien externe, une fois par exécution (`GET` quand le serveur refuse `HEAD`) | activé |
| Vérifier le contenu mixte (`checkMixedContent`) | Signaler les ressources `http://` sur des pages `https` | activé |
| Sitemap (`sitemap`) | `auto` lit les lignes `Sitemap:` de `robots.txt`, sinon `/sitemap.xml`. `off`, ou une URL de sitemap | `auto` |
| Respecter robots.txt (`respectRobots`) | Sauter les chemins interdits par `robots.txt`. Désactivez-le pour explorer un site de recette qui interdit tout | activé |
| `include` / `exclude` | Jusqu'à 20 préfixes de chemins ou globs chacun (`/blog`, `/*/print`). Un include qui commence par un hôte (`www.acme.com`) ajoute cet hôte au site exploré | aucun |
| `concurrency` | Requêtes parallèles, 1 à 4 | `2` |
| `delayMs` | Pause entre les requêtes, 0 à 5000 ms | `250` |
| Timeout (`timeout`) | Par requête, 1 à 30 s | `10s` |
| `maxRunDuration` | Une exécution toujours en cours après ce délai se termine avec ce qu'elle a trouvé, marquée incomplète. 5 min à 2 h | `30m` |
| `failOn` | Types de constat qui rendent l'exécution **indisponible** | `broken_link`, `mixed_content_active`, `sitemap_error` |

Constats :

| Type | Signification | Effet par défaut |
|------|---------|----------------|
| `broken_link` | Lien interne répondant 4xx/5xx, erreur réseau, ou boucle de redirection | indisponible |
| `broken_external_link` | Lien externe répondant 4xx/5xx ou erreur réseau | avertissement |
| `mixed_content_active` | Script, feuille de style, iframe, object ou action de formulaire `http://` sur une page `https` | indisponible |
| `mixed_content_passive` | Image, audio, vidéo ou source `http://` sur une page `https` | avertissement |
| `sitemap_error` | Sitemap injoignable ou XML invalide, ou URL listée ne répondant pas 2xx | indisponible |

- La sortie du résultat porte le compte par type, les 50 premiers constats, `newFindings`
  (constats absents de l'exécution précédente) et `pagesCrawled`. Les notifications d'incident
  nomment d'abord les nouveaux constats.
- La liste complète des constats des 5 dernières exécutions est téléchargeable depuis la page
  du contrôle (ou `GET /api/v1/orgs/{org}/checks/{check}/crawl-reports`). `GET
  .../checks/{check}/run` montre l'exécution en cours et un `DELETE` dessus l'annule.
- Chaque URL récupérée compte comme une exécution dans la limite de contrôles par minute de
  votre organisation : une exploration quotidienne de 500 pages compte 500 exécutions par
  jour.
- Une exploration s'exécute depuis une seule région. Elle peut être une
  [localisation privée](./private-locations.md#crawl-from-a-private-location) : les agents de
  la localisation explorent un intranet ou un site de recette que le cloud ne peut pas
  atteindre. Sa période minimale est `1h`, défaut `24h`.
- L'explorateur s'identifie comme `SolidPing-Crawler/<version> (+https://solidping.io/bot)` et
  n'analyse que du HTML rendu par le serveur (pas de JavaScript).

### Santé applicative {#application-health}

Lisez l'endpoint de santé que votre application expose déjà et obtenez un résultat **par
composant** (« Redis est indisponible », pas « assertion en échec »). Le contrôle envoie la
même requête qu'un contrôle HTTP, analyse le corps JSON selon l'un des formats ci-dessous et
le transforme en liste de composants. Un contrôle, un incident : les composants vivent dans la
sortie du résultat.

| Format (`format`) | Produit par | Statuts de composants |
|---|---|---|
| `spatie` | `spatie/laravel-health` : un tableau `checkResults` | `ok`, `warning`, `failed`/`crashed` (indisponible), `skipped` |
| `spring` | Spring Boot Actuator `/actuator/health` : `status` plus `components` (ou `details` historique). Les composants imbriqués sont nommés `parent.child` | `UP`, `DOWN`/`OUT_OF_SERVICE` (indisponible), `UNKNOWN` |
| `ietf` | IETF `draft-inadarei-api-health-check` (`application/health+json`) : un objet `checks`. Plusieurs entrées sous une même clé sont nommées `key#componentId` | `pass`, `warn`, `fail` (indisponible) |
| `aspnet` | ASP.NET Core HealthChecks (réponse du writer d'UI) : un objet `entries` | `Healthy`, `Degraded`, `Unhealthy` (indisponible) |
| `microprofile` | MicroProfile Health (Quarkus, Open Liberty) : un tableau `checks` de `{name, status}` | `UP`, `DOWN` (indisponible) |
| `simple` | Tout autre corps avec une chaîne `status` au niveau racine et aucun composant | `ok`/`up`/`pass`/`healthy`, `warn`/`degraded`, tout le reste est indisponible |

`auto` (le défaut) les essaie dans cet ordre et utilise le premier dont la forme JSON
correspond. L'URL n'est jamais utilisée pour la détection.

| Option | Description | Défaut |
|--------|-------------|---------|
| URL, méthode, en-têtes, `secretHeaders`, basic auth, TLS, redirections, `ipVersion`, tunnel SSH | Exactement les options de requête du [contrôle HTTP](#httphttps) | - |
| `format` | L'un des formats ci-dessus, ou `auto` | `auto` |
| `maxAge` | Les résultats dont l'horodatage (spatie `finishedAt`, ietf `time`) est plus ancien sont périmés et le contrôle est indisponible. `0` désactive. Ignoré par les formats sans horodatage | `10m` |
| `ignore` | Jusqu'à 50 noms de composants exclus du verdict (correspondance exacte) | aucun |
| `components` | Déclassement par composant : `{"Cache": {"onFailed": "warning"}}`. `onFailed` vaut `down` ou `warning` | aucun |

Les assertions de corps et de statut HTTP (`body_expect`, `body_pattern`,
`json_path_assertions`, `bodyAssertions`, `expected_status`, `expected_status_codes`) sont
refusées sur un health check : le document de santé est le seul juge de la réponse.

Les endpoints de santé répondent `503` avec un corps JSON quand ils sont en mauvaise santé
(Spring, ASP.NET), donc tout statut HTTP avec un corps analysable est jugé par le corps. Un
`503` avec un corps HTML est indisponible.

Le verdict, la première correspondance gagne :

1. Erreur réseau ou timeout : comme un contrôle HTTP.
2. Corps non JSON, aucun format ne correspond, ou le `format` forcé ne convient pas :
   **indisponible**, `health response not recognised`.
3. Résultats plus anciens que `maxAge` : **indisponible**, `health results are stale (last run
   23 min ago)`. Cela détecte la tâche planifiée qui calcule les résultats s'étant arrêtée.
4. Un composant non ignoré a échoué (et son `onFailed` est `down`) : **indisponible**.
5. Un composant non ignoré est en avertissement, ou a échoué avec `onFailed: warning` :
   **avertissement** (compte comme disponible, n'ouvre pas d'incident).
6. Aucun composant (`simple`) : le statut que l'application rapporte.
7. Sinon **disponible**. Les composants `skipped` et `unknown` sont affichés et ne changent
   jamais le statut.

La sortie comporte `format`, `finished_at`, les `components` (au plus 100,
`components_truncated` au-delà), et les listes de noms `failed` et `warning`. `error` liste
les composants en échec comme `Name: message`, joints avec `; `, pour que les notifications
les nomment sans changement de gabarit. Métriques : `components_total`, `components_failed`,
`components_warning`, plus les métadonnées numériques de composants comme
`meta.<component>.<key>` (au plus 20 par contrôle).

### Page de statut d'un fournisseur {#vendor-status}

Être alerté quand un fournisseur dont vous dépendez (GitHub, Cloudflare, OpenAI...) déclare
une panne sur sa propre page de statut, généralement avant que vos propres contrôles ne le
remarquent. Le contrôle lit quatorze formats de pages : le résumé Atlassian Statuspage v2
(`<url>/api/v2/summary.json`, que servent aussi les pages de statut de incident.io) et les
pages hébergées par Uptime.com (l'endpoint JSON `<url>/statuspage/<slug>/ajax`, celui que le
front-end de la page consulte elle-même, pas une API documentée), Instatus
(`<url>/v2/components.json`, plus `<url>/summary.json` pour le nom d'incident quand quelque
chose n'est pas disponible) Better Stack (`<url>/index.json`), Status.io
(`api.status.io/1.0/status/<page id>`, l'id trouvé dans le HTML de la page), UptimeRobot
(`<url>/api/getMonitorList/<key>`, la clé trouvée dans le HTML de la page) et Statuspal
(`statuspal.eu` ou `statuspal.io` `/api/v2/status_pages/<subdomain>/summary`, le sous-domaine
pris dans l'hôte de la page ou son HTML). Les hôtes d'API Status.io et Statuspal sont fixes,
jamais lus depuis la page. Les pages auto-hébergées sont lues aussi : Gatus
(`<url>/api/v1/endpoints/statuses`, chaque endpoint un composant, son id le `key`, le dernier
résultat décidant), Cachet (`<url>/api/v1/components`, toutes les pages, composants
désactivés sautés, plus `<url>/api/v1/incidents` quand quelque chose n'est pas disponible) et
Uptime Kuma (`<url>/api/status-page/<slug>` pour les noms et
`<url>/api/status-page/heartbeat/<slug>` pour les états ; `<slug>` vient d'une URL
`/status/<slug>`, `default` sinon). Deux pages spécifiques sont connues par leur hôte et
jamais sondées : Google Cloud (`status.cloud.google.com`, `<url>/incidents.json` ; la
consultation des composants liste `<url>/products.json`) et AWS (`health.aws.amazon.com`, ou
`status.aws.amazon.com` qui y redirige, `/public/currentevents`, un document JSON UTF-16
d'abord décodé). Elles listent les problèmes ouverts, pas les composants : un produit, service
ou région qu'aucun événement ouvert ne mentionne est disponible, et un id surveillé n'est
jamais signalé manquant. Slack est connu par son hôte aussi (`slack-status.com`, ou
`status.slack.com`) : `<url>/api/v2.0.0/current` liste les incidents actifs, chacun nommant
les services qu'il affecte (`Messaging`, `Login/SSO`...) ; un service surveillé est jugé d'après
les incidents actifs qui le listent, et celui qu'aucun ne liste est disponible. Enfin, un
simple flux RSS 2.0 ou Atom (Azure ne publie rien d'autre) est lu comme repli au mieux : son
`url` est l'URL du flux lui-même et il n'a pas de composants. Les pages Hund ne sont pas prises
en charge (pas de document JSON public), ni les pages construites sur d'autres produits.

Choisissez le fournisseur dans le catalogue (une quarantaine de fournisseurs) ou saisissez une
URL `https` personnalisée, puis sélectionnez éventuellement les composants qui vous importent.
Sans composant sélectionné, c'est la page entière qui est jugée.

| Périmètre | Statut page / composant | Résultat |
|---|---|---|
| Page entière | `none`, `maintenance` | disponible |
| Page entière | `minor` | avertissement |
| Page entière | `major`, `critical` | indisponible |
| Composants sélectionnés | `operational`, `under_maintenance` (`notification` sur Uptime.com, `OPERATIONAL` / `UNDERMAINTENANCE` sur Instatus, `operational` / `maintenance` sur Better Stack) | disponible |
| Composants sélectionnés | `degraded_performance` | avertissement |
| Composants sélectionnés | `partial_outage`, `major_outage` | indisponible |

Sur Status.io, les codes 100 (operational) et 200 (planned maintenance) sont disponibles, 300
est avertissement, 400, 500 et 600 (security event) sont indisponibles ; un composant avec des
localisations est aussi mauvais que sa pire. Sur UptimeRobot, un moniteur est disponible (un
en pause aussi), avertissement (`warning`) ou indisponible (`danger`). Sur Statuspal, aucun
incident et `scheduled` sont disponibles, `minor` est avertissement et `major` est
indisponible. Sur Instatus, `DEGRADEDPERFORMANCE` est avertissement et `PARTIALOUTAGE` /
`MAJOROUTAGE` indisponibles. Sur Better Stack, `degraded` est avertissement et `downtime`
indisponible. Sur Google Cloud, un incident ouvert (un sans `end`) est indisponible pour
`SERVICE_OUTAGE`, avertissement pour `SERVICE_DISRUPTION` et disponible pour
`SERVICE_INFORMATION` (`status_impact`, le champ dont la page publique tire ses icônes). Sur
AWS, un `status` d'événement à `1` (informational) est disponible, `2` (degradation)
avertissement et `3` (disruption) indisponible. Sur Gatus, un dernier résultat réussi est
disponible et un échoué indisponible ; un endpoint sans résultat est une erreur. Sur Cachet, 1
est disponible, 2 avertissement, 3 et 4 indisponibles. Sur Uptime Kuma, 1 (up) et 3
(maintenance) sont disponibles, 2 (pending) avertissement, 0 indisponible, et un moniteur sans
heartbeat est une erreur. Sur Slack, un incident actif de type `outage` est indisponible,
`incident` avertissement et `notice` disponible ; un `resolved` est ignoré. Sur un flux, une
entrée de moins de 24 heures dont le titre et le texte ne contiennent aucun de `resolved`,
`completed`, `mitigated`, `restored` ou `closed` est un avertissement, jamais indisponible.
Une valeur inconnue est une erreur, jamais indisponible.

Avec plusieurs composants sélectionnés, le pire statut gagne. Sur une page Uptime.com,
Instatus, Better Stack, Status.io, UptimeRobot, Statuspal, Gatus, Cachet ou Uptime Kuma, la
page entière est le pire composant (les en-têtes de groupe sont laissés de côté), jamais son
drapeau `global_is_operational`, qui est faux pendant une maintenance aussi.

| Option | Description | Défaut |
|--------|-------------|---------|
| `url` | Racine de la page de statut du fournisseur, `https` seulement. Un suffixe `/api/v2/summary.json` ou `/statuspage/<slug>` est retiré | requis |
| `components` | Jusqu'à 100 ids de composants à juger à la place de la page entière. Google Cloud : un id de produit du sélecteur, éventuellement `<productId>@<location>` (`...@europe-west1` ; un incident compte s'il liste cette localisation ou `global`). AWS : une clé de service `<service>-<region>` (`ec2-us-east-1`) ou une région nue (`us-east-1`) pour tous les services de cette région ; tapez-la, il n'y a pas de catalogue public | page entière |
| `provider` | Slug du catalogue, utilisé pour le nom par défaut. Il ne sélectionne pas le format de page (c'est `format`) ; un slug inconnu est rejeté, laissez-le donc de côté pour une page qui n'est pas dans le catalogue | aucun |
| `format` | `statuspage`, `uptime-com`, `instatus`, `better-stack`, `status-io`, `uptimerobot`, `statuspal`, `gatus`, `cachet`, `uptime-kuma`, `google-cloud`, `aws`, `slack` ou `feed`. Vide détecte à la première exécution et stocke | détecté |
| `pageSlug` | Identifiant de page d'Uptime.com (slug, conservé quand l'URL finit par `/statuspage/<slug>`), Status.io (id de page de 24 hex), UptimeRobot (clé de page) ou Statuspal (`<subdomain>@eu` ou `<subdomain>@io`) ou Uptime Kuma (slug, conservé quand l'URL finit par `/status/<slug>`) ; sinon détecté depuis la page | détecté |

- La période par défaut est `5m`.
- Le format `feed` est un repli au mieux. Un flux n'a ni composants ni statut machine, que des
  entrées datées : il ne peut distinguer une panne d'une notice (une entrée ouverte n'est
  jamais qu'un avertissement ; mettez l'escalade du contrôle sur avertissement pour être
  pagé), il oublie une entrée après 24 heures, il lit au plus 50 entrées, et il ne sait qu'une
  entrée est finie que si le texte le dit. Définissez `format: feed` explicitement quand
  l'URL du flux contient `/status/` ou `/api/v2` ; l'auto-détection lit l'URL normalisée comme
  toute URL de page.
- Détection de format : sans `format`, un hôte Google Cloud, AWS ou Slack est reconnu par son
  nom (sans sonde). Sinon la première exécution essaie le résumé Statuspage, puis cherche
  `/statuspage/<slug>` dans le HTML de la page et lit l'endpoint Uptime.com, après avoir essayé
  les documents Instatus et Better Stack, puis les identifiants Status.io, UptimeRobot et
  Statuspal dans le même HTML (récupéré une fois), puis les documents Gatus, Cachet et Uptime
  Kuma (une requête chacun) et, enfin, un flux RSS/Atom à l'URL elle-même. Le résultat est
  stocké dans la configuration du contrôle (`format`, `pageSlug`), pour que les exécutions
  suivantes fassent une requête. Une page qui n'est ni l'un ni l'autre est une erreur : « not
  a supported status page (Statuspage v2, Uptime.com, Instatus, Better Stack, Status.io,
  UptimeRobot, Statuspal, Gatus, Cachet, Uptime Kuma, Google Cloud, AWS, Slack or an RSS/Atom
  feed) ». Le formulaire l'affiche sous l'URL dès que vous saisissez la page ; créer le
  contrôle via l'API reste possible, et la première exécution rapporte le même message.
- Si une page change de produit, le `format` sauvegardé ne correspond plus et le contrôle
  échoue avec un message demandant de vider `format` ; videz-le (ou rechoisissez le
  fournisseur dans le formulaire) pour redétecter. Il n'y a pas de re-détection silencieuse.
- Injoignable est une erreur, jamais indisponible : si la page de statut ne peut pas être
  récupérée, répond autre chose que HTTP 200, ne renvoie pas de résumé v2, ou si un composant
  sélectionné n'existe plus (l'erreur nomme son id), le résultat est une erreur. Un
  fournisseur dont la page de statut est indisponible n'apprend rien sur le fournisseur, et
  n'ouvre jamais d'incident.
- La ligne `error` de la sortie nomme l'incident actif :
  `GitHub: "Incident with Actions" (major) https://stspg.io/xxxx`. La sortie porte aussi
  `components` (`id`, `name`, `status` de chaque composant de la page) et `incidents` (`name`,
  `impact`, `status`, `shortlink`, `updatedAt`), affichés sur la page du contrôle. La ligne
  `error` est définie aussi pour les résultats Warning, pas seulement Down.
- La récupération passe par la même garde de sortie, les mêmes tunnels et les mêmes timeouts
  qu'un contrôle HTTP.
- Placement régional : le contrôle peut tourner depuis n'importe quelle région, et les
  résultats ne dépendent pas de là où il tourne. Choisissez une seule région pour éviter
  plusieurs requêtes identiques par période.

## Sécurité et certificats {#security--certificates}

### Certificat SSL/TLS {#ssltls-certificate}

Surveillez l'expiration et la validité des certificats SSL/TLS.

| Option | Description | Exemple |
|--------|-------------|---------|
| Hôte | Nom d'hôte cible | `example.com` |
| Port | Port HTTPS | `443` |
| Jours d'avertissement | Jours avant expiration pour avertir | `30` |
| Jours critiques | Jours avant expiration pour alerter | `7` |
| Exiger un échange de clés post-quantique (`requirePostQuantum`) | Passer le contrôle en **Warning** quand le serveur ne négocie pas un échange de clés post-quantique | `true` |
| Exiger des certificats post-quantiques (`requirePostQuantumCertificate`) | Passer le contrôle en **Warning** quand un certificat de la chaîne n'est pas signé avec un algorithme post-quantique (ML-DSA) | `false` |

**Ce qui est vérifié :**
- Validité du certificat
- Date d'expiration
- Validation de la chaîne
- Vérification du nom d'hôte
- Échange de clés : chaque résultat rapporte le groupe négocié (`keyExchange`, p. ex.
  `X25519MLKEM768`) et s'il est post-quantique (`postQuantum`)
- Signatures : chaque certificat de la chaîne rapporte son algorithme de signature et son type
  de clé

**Échange de clés post-quantique.** Un échange de clés hybride tel que `X25519MLKEM768`
protège le trafic d'aujourd'hui contre les attaques « récolter maintenant, déchiffrer plus
tard ». Avec `requirePostQuantum` activé, un serveur qui ne négocie qu'un groupe classique
(`X25519`, `CurveP256`, ...) passe le contrôle en **Warning** : ambre, pas d'incident, pas de
notification, car l'endpoint fonctionne toujours et reste chiffré. Un certificat expirant ou
invalide le passe toujours **Down** comme d'habitude. L'option est désactivée par défaut. Dans
le tableau de bord, les nouveaux contrôles SSL créés à partir du 1ᵉʳ février 2027 démarrent
avec elle cochée ; les contrôles existants ne sont jamais modifiés.

**Certificats post-quantiques.** L'échange de clés protège le trafic ; la signature du
certificat prouve l'identité du serveur. Aucune autorité de certification publique n'émet
encore de certificats post-quantiques (ML-DSA), et les navigateurs ne les acceptent pas, donc
`requirePostQuantumCertificate` passe aujourd'hui tout site public en **Warning**. Elle est
utile pour une PKI privée qui émet déjà des certificats ML-DSA, ou quand les CA publiques
commenceront. Elle est désactivée par défaut et jamais cochée sur les nouveaux contrôles.
Chaque résultat rapporte `postQuantumCertificate` dans les deux cas.

### Expiration de domaine {#domain-expiration}

Surveillez l'expiration de l'enregistrement d'un nom de domaine. Les consultations passent par
RDAP (RFC 7480–7484), le successeur structuré de WHOIS basé sur HTTPS, avec un repli
automatique vers WHOIS quand RDAP ne peut répondre (pas de service RDAP pour le TLD, une
erreur de requête, ou une réponse sans date d'expiration).

Quelques ccTLD (`.io`, `.sh`, `.ac`) ont un service RDAP que le registre d'amorçage de l'IANA
ne liste pas : SolidPing connaît leur serveur RDAP et l'utilise plutôt que WHOIS. Quand WHOIS
est nécessaire, le serveur WHOIS de chaque TLD est recherché une fois par jour, pas à chaque
exécution.

Une consultation qui échoue sur une erreur réseau (connexion réinitialisée ou refusée, HTTP
429 ou 5xx) est retentée une fois après 2 secondes. Si elle échoue encore, le contrôle
rapporte **error** plutôt que **down** : le registre n'a pas pu être joint, ce qui ne dit rien
du domaine. Un domaine que le registre ne connaît pas reste **down**.

| Option | Description | Exemple |
|--------|-------------|---------|
| Domaine | Nom de domaine à vérifier | `example.com` |
| Jours d'avertissement | Jours avant expiration pour avertir | `30` |
| Jours critiques | Jours avant expiration pour alerter | `7` |
| Méthode de consultation (Avancé) | `auto` (défaut, RDAP d'abord avec repli WHOIS), `rdap` (RDAP seulement, pas de repli), ou `whois` (WHOIS seulement) | `auto` |

Le résultat du contrôle rapporte quel chemin a répondu via un champ `method`
(`"rdap"` ou `"whois"`) aux côtés des champs existants `expiry_date`, `days_remaining`,
et `registrar`.

L'expiration est graduée sur deux niveaux, exactement comme le contrôle SSL/TLS : à ou sous
**Jours critiques** le contrôle passe **indisponible** (pages) ; entre Critique et **Jours
d'avertissement** il rapporte **avertissement** (ambre, compte comme disponible, pas
d'incident). Les contrôles existants qui ne définissent que le seuil unique historique
continuent de fonctionner sans changement — il est traité comme Jours critiques, les Jours
d'avertissement valant par défaut la même valeur.

#### Renouvellement déjà payé {#domain-paid-until}

*Depuis la v0.73.*

Un registrar prélève souvent le paiement du prochain renouvellement plusieurs semaines à
l'avance et affiche aussitôt la nouvelle date d'expiration dans sa console, mais ne renouvelle
auprès du registre que quelques jours avant l'expiration, voire le jour même. D'ici là, RDAP et
WHOIS donnent encore l'ancienne date, et le contrôle avertit, puis alerte, pour un
renouvellement pourtant déjà payé.

Renseignez **Date d'expiration chez le registrar** avec la date affichée par le registrar. Tant
que la date d'expiration du registre est encore à venir et antérieure à cette date, les Jours
d'avertissement et les Jours critiques décomptent jusqu'à cette date. Le contrôle ignore le
champ :

- dès que le registre publie une date égale ou postérieure (le renouvellement est fait :
  mettez le champ à jour l'année suivante, ou videz-le) ;
- dès que la date d'expiration du registre est passée : le domaine a bien expiré, quoi qu'il ait
  été payé, donc le contrôle passe **indisponible**.

Le résultat porte alors `paid_until`, et `paid_days_remaining` quand le champ pilote les seuils.

### DNSBL (DNS Blocklist) {#dnsbl-dns-blocklist}

Vérifiez si une adresse IP ou un nom d'hôte est listé sur des listes de blocage DNS (DNSBL)
telles que Spamhaus, SpamCop, Barracuda ou UCEPROTECT. C'est essentiel pour surveiller la
réputation des serveurs de messagerie et des IP publiques.

| Option | Description | Défaut |
|--------|-------------|---------|
| Cible | Adresse IPv4 ou nom d'hôte à vérifier | - (requis) |
| Listes de blocage | Liste de zones DNSBL à interroger | `zen.spamhaus.org`, `bl.spamcop.net`, `b.barracudacentral.org`, `dnsbl-1.uceprotect.net` |
| Serveur de noms | Résolveur DNS personnalisé (`host` ou `host:port`, port 53 par défaut) | résolveur système |
| Timeout | Délai d'expiration de la requête (max `60s`) | `10s` |

Les noms d'hôte sont résolus en IPv4 avant consultation. Le statut du résultat suit cette
table :

| Issue | Statut |
|---|---|
| Listé sur au moins une liste de blocage | **Indisponible** |
| Non listé, mais au moins une liste de blocage a refusé de répondre avec un code `127.255.255.x` | **Avertissement** (affiché comme **Dégradé**, compte comme disponible, n'ouvre pas d'incident) |
| Propre sur au moins une liste de blocage, les autres propres ou en timeout | **Disponible** |
| Toutes les listes de blocage en timeout ou en échec (SERVFAIL) sans code de refus | **Timeout** |

**Codes d'erreur/statut.** Les DNSBL réservent la plage `127.255.255.0/24` aux réponses
d'erreur et de statut plutôt qu'aux listages réels — Spamhaus, par exemple, renvoie
`127.255.255.254` quand une requête arrive via un résolveur public/ouvert (refusée) et
`127.255.255.255` quand une limite de débit est dépassée. SolidPing traite toute réponse
`127.255.255.x` comme un code d'erreur, **pas** un listage : la zone concernée est rapportée
comme non concluante et le code brut apparaît sous `error_codes` dans la sortie du contrôle.
Le contrôle passe **dégradé** (Warning) plutôt qu'indisponible, car un refus signifie *nous
n'avons pas pu vérifier*, pas *la cible est listée*, et le `message` de la sortie nomme la
zone, le code, son sens et la correction, p. ex. `zen.spamhaus.org returned
127.255.255.254: query via a public resolver refused, use a private resolver (nameserver
option) or a Spamhaus DQS key`.

**Spamhaus depuis des IP de cloud.** Comme les workers tournent sur un cloud public (et
utilisent les résolveurs partagés du fournisseur), la zone publique `zen.spamhaus.org` sera
typiquement **refusée** avec `127.255.255.254`, ce qui laisse le contrôle dégradé. Pour le
corriger et obtenir des résultats Spamhaus fiables, utilisez le
[Data Query Service (DQS)](https://www.spamhaus.com/product/data-query-service/) de Spamhaus :
configurez les zones de liste de blocage avec clé de compte DQS et un résolveur dédié via les
options **Blocklists** et **Nameserver** plutôt que d'interroger la zone publique
`zen.spamhaus.org`.

## Bases de données {#database-checks}

### PostgreSQL {#postgresql}

Surveillez la connectivité et l'exécution de requêtes d'une base PostgreSQL.

**Format d'URL :**
```
postgres://user:password@hostname:5432/database
```

| Option | Description | Exemple |
|--------|-------------|---------|
| URL | Chaîne de connexion | `postgres://user:pass@db:5432/mydb` |
| Requête | Requête de test facultative | `SELECT 1` |
| Timeout | Délai d'expiration de connexion | `10s` |

### MySQL / MariaDB {#mysql--mariadb}

Surveillez la connectivité et l'exécution de requêtes d'une base MySQL ou MariaDB.

**Format d'URL :**
```
mysql://user:password@hostname:3306/database
```

| Option | Description | Exemple |
|--------|-------------|---------|
| URL | Chaîne de connexion | `mysql://user:pass@db:3306/mydb` |
| Requête | Requête de test facultative | `SELECT 1` |
| Timeout | Délai d'expiration de connexion | `10s` |

Le nom d'utilisateur, le mot de passe et le nom de base ne doivent contenir aucun de
`@ / ( ) ? & :` (une référence `${env:NAME}` ou `${param:KEY}` convient). Utilisez un compte de
surveillance dédié dont le mot de passe les évite. Le contrôle ne laisse jamais le serveur
lire des fichiers locaux (`LOAD DATA LOCAL INFILE` est toujours désactivé).

### MongoDB {#mongodb}

Surveillez la connectivité MongoDB avec la commande ping.

**Format d'URL :**
```
mongodb://user:password@hostname:27017/database
```

| Option | Description | Exemple |
|--------|-------------|---------|
| URL | Chaîne de connexion | `mongodb://user:pass@db:27017/mydb` |
| Timeout | Délai d'expiration de connexion | `10s` |

Les noms d'utilisateur et mots de passe peuvent contenir n'importe quel caractère, `@`, `:`,
`/` et `?` inclus :
SolidPing les transmet au pilote tels quels, jamais dans une chaîne de connexion. Les
identifiants s'authentifient auprès de la base `admin` avec SCRAM. L'hôte doit être
un nom d'hôte ou une adresse IP.

### Redis {#redis}

Surveillez la disponibilité d'un serveur Redis avec la commande PING.

**Format d'URL :**
```
redis://hostname:6379
redis://:password@hostname:6379
```

| Option | Description | Exemple |
|--------|-------------|---------|
| URL | Chaîne de connexion | `redis://redis:6379` |
| Timeout | Délai d'expiration de connexion | `10s` |

### Microsoft SQL Server {#microsoft-sql-server}

Surveillez la connectivité et l'exécution de requêtes d'une base MSSQL.

**Format d'URL :**
```
sqlserver://user:password@hostname:1433?database=mydb
```

| Option | Description | Exemple |
|--------|-------------|---------|
| URL | Chaîne de connexion | `sqlserver://sa:pass@db:1433?database=mydb` |
| Requête | Requête de test facultative | `SELECT 1` |
| Timeout | Délai d'expiration de connexion | `10s` |

### Oracle Database {#oracle-database}

Surveillez la connectivité et l'exécution de requêtes d'une base Oracle.

**Format d'URL :**
```
oracle://user:password@hostname:1521/service
```

| Option | Description | Exemple |
|--------|-------------|---------|
| URL | Chaîne de connexion | `oracle://user:pass@db:1521/orcl` |
| Requête | Requête de test facultative | `SELECT 1 FROM DUAL` |
| Timeout | Délai d'expiration de connexion | `10s` |

### ClickHouse {#clickhouse}

Surveillez la connectivité et l'exécution de requêtes ClickHouse via le **protocole natif
(binaire)** — pas l'interface HTTP — pour que le contrôle exerce le même transport que vos
clients analytiques.

| Option | Description | Exemple |
|--------|-------------|---------|
| Hôte | Nom d'hôte du serveur | `clickhouse.example.com` |
| Port | Port natif. Défaut `9000`, ou `9440` quand TLS est activé | `9000` |
| Nom d'utilisateur | Facultatif, défaut à l'utilisateur `default` de ClickHouse | `monitor` |
| Mot de passe | Mot de passe facultatif | |
| Base | Facultatif, défaut à `default` | `metrics` |
| Utiliser TLS | Protocole natif sur TLS (requis par ClickHouse Cloud) | `false` |
| Vérifier le certificat TLS | Valider le certificat du serveur. Requiert TLS | `false` |
| Requête | Requête de test facultative, doit commencer par `SELECT` | `SELECT 1` |
| Timeout | Délai d'expiration de connexion (max `30s`) | `10s` |

Le contrôle ping le serveur, puis exécute la requête et rapporte sa première cellule. La
version du serveur est rapportée dans la sortie du résultat, et `connection_time_ms` /
`query_time_ms` / `total_time_ms` sont enregistrés comme métriques.

## Services de messagerie {#email-services}

### SMTP {#smtp}

Surveillez la disponibilité d'un serveur SMTP avec authentification facultative.

**Format d'URL :**
```
smtp://hostname:25
smtp://hostname:587
smtps://hostname:465  # With SSL
```

| Option | Description | Exemple |
|--------|-------------|---------|
| Hôte | Serveur SMTP | `smtp.example.com` |
| Port | Port SMTP | `25`, `587`, `465` |
| STARTTLS | Activer STARTTLS | `true` / `false` |
| Auth | Tester l'authentification | `user:password` |
| Timeout | Délai d'expiration de connexion | `10s` |

#### Mode envoi : un vrai e-mail sonde {#smtp-send-mode}

Par défaut le contrôle SMTP s'arrête à la poignée de main (EHLO/STARTTLS/AUTH) — il prouve que
le serveur est joignable et, éventuellement, que les identifiants fonctionnent, mais pas que
le courrier soumis à ce serveur est réellement **délivré**. Le **mode envoi** comble ce
manque : à chaque exécution du contrôle, après la poignée de main normale, SolidPing soumet un
vrai e-mail généré par le système à travers le serveur surveillé et l'adresse à l'adresse à
jeton d'un [contrôle Email Reception](#email-reception-passive-inbox) appairé.

| Option | Description |
|--------|-------------|
| Envoyer un e-mail sonde | Active le mode envoi |
| Mail From | Expéditeur d'enveloppe de l'e-mail sonde — la politique d'envoi du serveur surveillé (alignement SPF/DKIM, ACL de relais) le dicte généralement |
| Vérification de délivrance | Choisissez un [contrôle Email Reception](#email-reception-passive-inbox) appairé ; le tableau de bord en tire l'adresse du destinataire |

Le message lui-même est entièrement généré par le système — il n'y a ni champ sujet ni champ
corps à remplir, par conception : cela empêche la fonctionnalité de devenir un moyen d'envoyer
du courrier arbitraire via un serveur surveillé. Il porte deux en-têtes que le contrôle Email
Reception lit pour attribuer et dater la délivrance :

```
X-SolidPing-Check: <the sending SMTP check's UID>
X-SolidPing-Sent-At: <RFC3339 send time>
```

Si un serveur de messagerie intermédiaire supprime ces en-têtes, le contrôle Email Reception
continue de se remplir normalement — seule l'attribution est perdue, et la latence retombe sur
l'en-tête `Date` du courrier (voir
[délai de délivrance maximal](#email-max-delivery-delay)).

**Les deux contrôles se répartissent proprement les responsabilités :**
- Le propre résultat du **contrôle SMTP** reflète **la soumission seulement** — un `250`
  après `DATA` est disponible (avec `submission_ms` enregistré), tout rejet est indisponible
  avec la réponse du serveur.
- Le **contrôle Email Reception** appairé reflète **la délivrance de bout en bout** — il passe
  indisponible (via sa logique passive de retard normale) si les sondes cessent d'arriver dans
  sa période.

Les échecs de soumission et les échecs de délivrance sont des problèmes différents avec des
corrections différentes, donc les garder en deux contrôles donne à chacun son propre cycle de
vie d'incident.

**Dimensionner la période du contrôle appairé.** La période du contrôle Email Reception *est*
le délai de délivrance. Dimensionnez-le généreusement :

```
email check period ≥ SMTP check interval + worst acceptable delivery time
```

Le greylisting en particulier peut légitimement retarder un premier expéditeur de plusieurs
minutes — un contrôle appairé trop serré clignotera sur rien d'autre que le comportement
normal du greylisting.

**Un plancher de 60 secondes s'applique aux contrôles SMTP en mode envoi** — chaque exécution
envoie un vrai e-mail, donc un intervalle rapide non borné pourrait inonder la boîte appairée.

Plusieurs contrôles SMTP *peuvent* cibler le même contrôle Email Reception — les en-têtes
gardent chaque arrivée attribuable à son expéditeur — mais apparier un contrôle SMTP à un
contrôle Email Reception dédié est la configuration recommandée ; l'état
disponible/indisponible d'une cible partagée confondrait sinon plusieurs expéditeurs. Créez
d'abord le contrôle Email Reception, puis sélectionnez-le dans le sélecteur de délivrance du
contrôle SMTP — SolidPing ne propose pas de le créer à votre place, pour garder indépendants
les cycles de vie des deux contrôles (supprimez/renommez l'un sans surprendre l'autre).

:::note Nécessite une boîte de réception configurée
Le mode envoi exige que l'instance ait une boîte de réception e-mail configurée (la même que
celle des contrôles Email Reception pour recevoir le courrier) — voir [Email
Reception](#email-reception-passive-inbox).
L'adresse du destinataire doit aussi être au domaine de cette boîte ; SolidPing refuse tout
autre.
:::

**Sous le capot, l'adresse du destinataire est stockée sur le contrôle, pas résolue au moment
de l'envoi.** Choisir un contrôle de délivrance dans le tableau de bord ne fait que remplir
l'adresse pour vous — la même sonde fonctionne à l'identique depuis n'importe quel worker, y
compris une [localisation privée / agent déporté](./private-locations.md), sans configuration
supplémentaire. Une conséquence vaut d'être connue : SolidPing ne vérifie pas que le contrôle
de délivrance que vous nommez appartient à votre organisation dès lors que ce n'est plus
qu'une adresse — n'importe qui connaissant l'adresse à jeton d'un autre contrôle pourrait en
principe y viser une sonde aussi. La restriction au domaine de la boîte de réception tient
toujours absolument (un destinataire hors de la boîte de réception propre de l'instance n'est
jamais possible), et l'adresse à jeton elle-même est exactement aussi impossible à deviner
qu'elle l'a toujours été.

### IMAP {#imap}

Surveillez la disponibilité et l'authentification d'un serveur IMAP.

**Format d'URL :**
```
imap://hostname:143
imaps://hostname:993  # With SSL
```

| Option | Description | Exemple |
|--------|-------------|---------|
| Hôte | Serveur IMAP | `imap.example.com` |
| Port | Port IMAP | `143`, `993` |
| TLS | Utiliser TLS implicite | `true` / `false` |
| STARTTLS | Activer STARTTLS | `true` / `false` |
| Timeout | Délai d'expiration de connexion | `10s` |

:::tip Le port 993 signifie toujours TLS implicite
Quand vous créez le contrôle comme configuration JSON plutôt qu'URL, définissez `"tls": true`
explicitement aux côtés de `"port": 993` — SolidPing dérive aussi le TLS implicite
automatiquement du port 993 si `tls`/`starttls` sont tous deux non définis, mais l'écrire
explicitement garde une configuration copiée-collée sans ambiguïté.
:::

### POP3 {#pop3}

Surveillez la disponibilité et l'authentification d'un serveur POP3.

**Format d'URL :**
```
pop3://hostname:110
pop3s://hostname:995  # With SSL
```

| Option | Description | Exemple |
|--------|-------------|---------|
| Hôte | Serveur POP3 | `pop3.example.com` |
| Port | Port POP3 | `110`, `995` |
| TLS | Utiliser TLS implicite | `true` / `false` |
| STARTTLS | Activer STARTTLS | `true` / `false` |
| Timeout | Délai d'expiration de connexion | `10s` |

:::tip Le port 995 signifie toujours TLS implicite
Quand vous créez le contrôle comme configuration JSON plutôt qu'URL, définissez `"tls": true`
explicitement aux côtés de `"port": 995` — SolidPing dérive aussi le TLS implicite
automatiquement du port 995 si `tls`/`starttls` sont tous deux non définis, mais l'écrire
explicitement garde une configuration copiée-collée sans ambiguïté.
:::

### Email Reception (boîte de réception passive) {#email-reception-passive-inbox}

Vérifiez la **délivrance** e-mail de bout en bout plutôt que la simple connectivité du
serveur. SolidPing génère une adresse unique pour le contrôle ; quand un message arrive à
cette adresse, le contrôle est marqué disponible. C'est idéal pour surveiller une chaîne
d'envoi complète (file → relais → boîte de réception).

| Option | Description | Défaut |
|--------|-------------|---------|
| Jeton | Partie secrète de l'adresse de réception unique. Toujours généré par le serveur : un `token` envoyé à la création, à la mise à jour ou à l'import est ignoré, et un contrôle cloné en reçoit un nouveau | auto-généré |

Le domaine de réception est configuré par votre administrateur. Pointez un e-mail de test
périodique (ou la tâche « envoyer un heartbeat » de votre application) vers l'adresse
générée, et SolidPing déclare un incident si le courrier attendu cesse d'arriver.

L'adresse ressemble à `<token>@<address domain>`. Un message compte comme **disponible** par
défaut. Pour rapporter un autre statut, utilisez le plus-addressing (`<token>+down@…`, aussi
`+error`, `+running`, `+up`), un en-tête `X-SolidPing-Status`, ou une étiquette de style
`[DOWN]` au début du sujet, dans cet ordre de priorité.

#### Comment le courrier parvient à SolidPing (JMAP) {#email-reception-jmap}

SolidPing n'exécute pas de serveur de messagerie. Il lit une boîte aux lettres partagée via
[JMAP](https://jmap.io/) (RFC 8620 et RFC 8621), pour que tout serveur ou fournisseur de
messagerie parlant JMAP puisse l'héberger. Chaque adresse du domaine d'adresses doit être
délivrée à cette boîte (un alias catch-all ou joker).

Un administrateur la configure une fois par instance sous **Server → Email Inbox** :

| Champ | Description | Défaut |
|-------|-------------|---------|
| JMAP Session URL | La ressource de session du serveur, p. ex. `https://jmap.example.com/.well-known/jmap` | — |
| Nom d'utilisateur / Mot de passe | Identifiants HTTP Basic ; un mot de passe d'application ou un jeton convient | — |
| Address Domain | Domaine des adresses de contrôle générées | — |
| Inbox Mailbox | Boîte que SolidPing lit | `Inbox` |
| Processed Mailbox | Où les messages traités sont déplacés ; créée si absente | `Processed` |
| Intervalle de sondage de repli | Secondes entre les synchronisations quand le push est indisponible ou silencieux | `900` |
| Rétention Traités / Échecs | Jours avant que les messages traités / non appariés partent à la corbeille | `30` / `7` |

**Test Connection** vérifie les identifiants et les boîtes, et
**Sync Now** force une synchronisation. Quand le serveur annonce une URL de push JMAP
(EventSource), SolidPing réagit aux nouveaux messages en quelques secondes et le statut affiche
**Live**. Sinon, il sonde à l'intervalle de repli et affiche **Polling** : mettez la période du
contrôle email-reception au-dessus de cet intervalle, ou abaissez l'intervalle.

:::note Contrôle passif
Les contrôles email-reception ne font que recevoir — SolidPing attend du courrier au lieu de
sonder activement un serveur. Combinez-le avec un [contrôle SMTP](#smtp) pour surveiller aussi
la connectivité sortante, ou utilisez le [mode envoi](#smtp-send-mode) SMTP pour que SolidPing
génère et soumette cet e-mail sonde pour vous automatiquement.
:::

#### Deux sortes de lignes de résultat {#email-result-rows}

Exactement comme le [contrôle Heartbeat](#heartbeat-result-rows), un contrôle email-reception
écrit deux sortes de ligne : la ligne **signal** enregistrée quand un message arrive réellement,
et la ligne **évaluation du planificateur** que SolidPing écrit à chaque période. Les lignes
d'évaluation portent `evaluation: true`, aucune région, et `lastSignalAt` /
`lastSignalResultUid` pointant vers le dernier e-mail reçu ; les lignes signal ne portent rien
de cela. Les messages se lisent `Email on time`,
`Email overdue`, `Last email reported failure` et `No email received`,
suivant la même table. Branchez sur `evaluation`, pas sur le texte du message.

Comme un contrôle heartbeat, un contrôle email-reception n'a pas de régions et suit les mêmes
règles de timing : 1× la période, et 2 périodes de grâce pour un nouveau contrôle qui n'a pas
encore reçu son premier e-mail.

#### Délai de délivrance maximal {#email-max-delivery-delay}

Définissez `max_delivery_delay` (une durée telle que `10m`, au moins `1m` et inférieure à la
période du contrôle) pour faire échouer un courrier mettant trop de temps à arriver.

L'heure d'envoi d'un courrier vient de l'une de deux sources, enregistrée dans le résultat
comme `sentAtSource` :

- `header` : l'en-tête `X-SolidPing-Sent-At` qu'un [contrôle SMTP en mode
  envoi](#smtp-send-mode) appairé pose sur sa sonde. C'est l'horloge propre de SolidPing et
  elle gagne toujours quand elle est présente.
- `date` : sinon, l'en-tête `Date` du courrier. Tout expéditeur (un rapport cron, la sonde
  propre d'une application) obtient ainsi une latence, mais c'est l'horloge de l'expéditeur :
  une horloge décalée décale la latence.

Un courrier sans l'un ni l'autre, ou dont l'heure d'envoi est après sa réception ou plus de
24 heures avant elle (un problème d'horloge), n'obtient pas de latence et n'est jamais jugé en
retard.

La durée du résultat d'un contrôle e-mail est la latence de délivrance (envoi à réception),
donc le graphique de temps de réponse et la règle lente la voient. Avec une limite définie :

- **Arrivé en retard.** Le résultat est `down` avec `delivered after 13m29s, limit 10m`.
  Un `down` explicite de l'expéditeur l'emporte sur le délai ; quand l'authentification de
  l'expéditeur échoue aussi, les deux messages sont joints.
- **Jamais arrivé.** Avec un contrôle SMTP appairé, le contrôle passe `down` à l'heure d'envoi
  + limite, sans attendre sa période, avec
  `sent at 09:52, not received after 10m` (une ligne par sonde manquée). Un contrôle alimenté
  uniquement par du courrier tiers n'a pas d'envoi à attendre, donc il garde le verdict basé
  sur la période. Une sonde qui arrive ensuite est enregistrée comme en retard. Le contrôle
  se rétablit à la prochaine sonde arrivant à temps.

Conseil : une limite de 10 minutes appelle une sonde SMTP **horaire**, pas quotidienne.
La règle lente vaut par défaut 3 sondes lentes sur 6, donc pour un courrier par jour mettez-la
à 1 sur 1.

## Accès distant {#remote-access}

### SSH {#ssh}

Surveillez la disponibilité d'un serveur SSH.

**Format d'URL :**
```
ssh://hostname:22
```

| Option | Description | Exemple |
|--------|-------------|---------|
| Hôte | Serveur SSH | `server.example.com` |
| Port | Port SSH | `22` |
| Timeout | Délai d'expiration de connexion | `10s` |

Un contrôle SSH avec `expected_fingerprint` et des identifiants peut servir de
[tunnel](./tunnels.md) à d'autres contrôles. Il peut lui-même être tunnéliqué
(`tunnelCheckUid`) : le contrôle se connecte alors à son serveur via le tunnel référencé,
ce qui construit une [chaîne de tunnels](./tunnels.md#chained-tunnels).

### SOCKS5 {#socks5}

Surveillez un proxy SOCKS5 (RFC 1928). Le contrôle se connecte au proxy, exécute le salut et,
avec un nom d'utilisateur, l'authentification nom d'utilisateur/mot de passe (RFC 1929). Avec
une **cible de test**, il demande aussi au proxy de `CONNECT` vers ce `host:port`, ce qui
prouve que le proxy transmet et pas seulement qu'il authentifie. Un contrôle socks5 est aussi
un [tunnel](./tunnels.md) : d'autres contrôles peuvent atteindre leur cible via le proxy.

| Option | Description | Défaut |
|--------|-------------|---------|
| Hôte | Nom d'hôte ou IP du proxy | - (requis) |
| Port | Port du proxy | `1080` |
| Nom d'utilisateur | Nom d'utilisateur pour l'authentification RFC 1929. Vide : le contrôle n'offre que « aucune authentification » | désactivé |
| Mot de passe | Mot de passe (au plus 255 octets). Stocké chiffré ; les références `${env:NAME}` fonctionnent comme partout ailleurs | désactivé |
| Timeout | Délai d'expiration de toute la sonde (max `60s`) | `10s` |
| Cible de test (`testTarget`) | `host:port` vers lequel `CONNECT` via le proxy. Le nom d'hôte est envoyé non résolu, le proxy le résout | désactivé |

- Métriques : `connection_time_ms` (connexion TCP au proxy), `handshake_time_ms` (salut et
  authentification) et, avec une cible de test, `connect_request_time_ms`.
- **Indisponible** quand le proxy ne peut pas être atteint, rejette les identifiants, n'accepte
  aucune des méthodes offertes, ou refuse le `CONNECT`. La sortie nomme le `step` en échec
  (`connect`, `handshake`, `connect_request`) et, pour un `CONNECT` refusé, le `reply_code`
  SOCKS (par exemple `2`, connexion non autorisée par le jeu de règles, ou `5`, connexion
  refusée).
- Le proxy est joint via la politique de sortie du worker, comme toute autre cible, ou via un
  tunnel quand le contrôle socks5 a lui-même un `tunnelCheckUid`.

### FTP {#ftp}

Surveillez la disponibilité d'un serveur FTP.

**Format d'URL :**
```
ftp://hostname:21
```

| Option | Description | Exemple |
|--------|-------------|---------|
| Hôte | Serveur FTP | `ftp.example.com` |
| Port | Port FTP | `21` |
| Timeout | Délai d'expiration de connexion | `10s` |

### SFTP {#sftp}

Surveillez la disponibilité d'un serveur SFTP.

**Format d'URL :**
```
sftp://hostname:22
```

| Option | Description | Exemple |
|--------|-------------|---------|
| Hôte | Serveur SFTP | `sftp.example.com` |
| Port | Port SFTP | `22` |
| Timeout | Délai d'expiration de connexion | `10s` |
| Empreinte de clé d'hôte | Épinglage facultatif de la clé d'hôte du serveur | `SHA256:uNiVztks…` |

**Épingler la clé d'hôte.** Laissez *Empreinte de clé d'hôte* vide et le contrôle
accepte la clé que le serveur présente — c'est une sonde de joignabilité contre un hôte que
vous possédez. Dans tous les cas, l'empreinte que le serveur a réellement présentée est écrite
dans la sortie du contrôle comme `host_key_fingerprint`, pour que vous puissiez la lire sur un
contrôle réussi et la recoller dans le champ. Une fois définie, un serveur présentant une clé
différente fait échouer le contrôle avec les deux empreintes dans le message, et le rejet a
lieu pendant la poignée de main plutôt qu'après. La valeur utilise la même forme `SHA256:…`
que le contrôle SSH, donc `ssh-keyscan host | ssh-keygen -lf -` la produit.

## Messagerie et flux {#messaging--streaming}

### gRPC {#grpc}

Surveillez des services gRPC avec le protocole standard de health check (`grpc.health.v1`).

**Format d'URL :**
```
grpc://hostname:50051
```

| Option | Description | Exemple |
|--------|-------------|---------|
| Hôte | Serveur gRPC | `api.example.com` |
| Port | Port gRPC | `50051` |
| Service | Nom du service à vérifier — laissez vide pour la santé globale du serveur | `my.service.v1` |
| TLS | Chiffrer la connexion | `true` / `false` |
| Sauter la vérification TLS | Accepter un certificat invalide, expiré ou auto-signé | `true` / `false` |
| Métadonnées | Métadonnées de requête envoyées à chaque RPC de santé, stockées en clair | `x-tenant: acme` |
| Métadonnées secrètes | Idem, mais stockées chiffrées — pour les bearers et les clés d'API | `authorization: Bearer …` |
| Timeout | Délai d'expiration global du contrôle (1–30 s) | `10s` |

**Service nommé ou santé globale.** Sans nom de service, le contrôle demande la santé globale
du serveur, à laquelle tout serveur de santé répond. Avec un nom de service, il demande ce
service précis — et si le serveur ne l'a jamais enregistré, le contrôle rapporte `service
"…" is not registered with the health server` plutôt qu'une erreur RPC `NotFound` brute. Un
service qui répond `NOT_SERVING` est rapporté **indisponible mais toujours daté**, pour que
vous puissiez voir un service ralentir avant qu'il ne se vide.

**Modes TLS.** `tls: false` parle HTTP/2 en clair (h2c). `tls: true` vérifie normalement le
certificat du serveur. `tls: true` avec `tlsSkipVerify: true` chiffre la connexion mais
accepte tout certificat — utile pour un service interne avec un certificat auto-signé, mais
cela signifie que le contrôle rapporte disponible même quand le certificat est invalide ou
expiré.

**Métadonnées de requête.** Les deux tables sont envoyées comme métadonnées de requête gRPC
sur le RPC de santé, ce qui permet de vérifier un endpoint de santé derrière un proxy
authentifiant. `metadata` reste dans la configuration publique et recherchable ;
`secretMetadata` est chiffré au repos et jamais renvoyé par l'API. Les clés doivent être en
minuscules (gRPC les met en minuscules sur le câble) et n'utiliser que lettres, chiffres,
`-`,
`.` ou `_` ; le préfixe `grpc-` est réservé par le runtime gRPC et les clés `-bin`
(métadonnées binaires) ne sont pas prises en charge.

**Métriques.** La connexion est établie et datée phase par phase plutôt que d'être absorbée
par le premier RPC :

| Métrique | Signification |
|--------|---------|
| `dns_time_ms` | Résolution du nom. Absente pour un littéral IP et pour un contrôle tunnéliqué (qui résout de l'autre côté du bastion) |
| `connect_time_ms` | Connexion TCP |
| `tls_time_ms` | Poignée de main TLS. Absente pour un contrôle en clair (h2c) |
| `rpc_time_ms` | Le RPC de santé lui-même |
| `total_time_ms` | De bout en bout |

Un contrôle en échec nomme la phase où il est mort (`dns`, `connect`, `tls-handshake` ou
`rpc`), pour qu'un nom qui ne résout pas, un port refusé, une poignée de main TLS cassée et un
service en mauvaise santé ne soient plus le même message d'erreur.

:::note Déprécié
Les options `keyword` / `invertKeyword` correspondent à une sous-chaîne de l'énumération de
statut de service (`SERVING` / `NOT_SERVING`), que le contrôle de statut de service couvre déjà.
Elles fonctionnent encore pour les contrôles qui les définissent, mais elles ne sont pas
proposées dans le tableau de bord et ne devraient pas être utilisées pour de nouveaux
contrôles.
:::

### Kafka {#kafka}

Surveillez la connectivité des brokers Apache Kafka.

**Format d'URL :**
```
kafka://hostname:9092
```

| Option | Description | Exemple |
|--------|-------------|---------|
| Broker | Adresse du broker Kafka | `kafka:9092` |
| Timeout | Délai d'expiration de connexion | `10s` |

### RabbitMQ {#rabbitmq}

Surveillez RabbitMQ, dans l'un de deux modes.

Le **mode AMQP** (le défaut) se connecte via le protocole AMQP lui-même et, éventuellement,
inspecte la profondeur et le nombre de consommateurs d'une file :

| Option | Description | Exemple |
|--------|-------------|---------|
| Hôte | Nom d'hôte RabbitMQ | `rabbitmq.example.com` |
| Port | Port AMQP | `5672` |
| Nom d'utilisateur / Mot de passe | Identifiants AMQP | `guest` / `guest` |
| Virtual Host | vhost AMQP | `/` |
| File | File à inspecter (facultatif) | `my-queue` |
| TLS | Se connecter via `amqps://` | |
| Timeout | Délai d'expiration de connexion | `10s` |

Le **mode Management** parle à l'API de gestion HTTP de RabbitMQ à la place. Il conserve la
même sonde compatible ascendante disponible/indisponible (`GET /api/health/checks/alarms`
— indisponible dès que l'alarme de ressource propre de RabbitMQ est déjà active et bloque les
éditeurs), et ajoute par-dessus une couche d'alerte précoce : il lit aussi les chiffres de
mémoire et disque de chaque nœud depuis `GET /api/nodes` et peut les noter selon des seuils
deux niveaux avertissement/critique — pour qu'un contrôle puisse paguer *avant* que le
watermark propre de RabbitMQ ne bascule, pas seulement une fois qu'il l'a fait.

| Option | Description | Exemple |
|--------|-------------|---------|
| Hôte | Nom d'hôte RabbitMQ | `rabbitmq.example.com` |
| Port Management | Port de l'API de gestion | `15672` |
| Nom d'utilisateur / Mot de passe | Identifiants de l'API de gestion | `guest` / `guest` |
| Mémoire utilisée avertissement/critique | Plafond de mémoire utilisée : un pourcentage du watermark élevé de RabbitMQ, ou une taille en octets | `80%`, `1.5GiB` |
| Disque libre avertissement/critique | Plancher de disque libre : une taille en octets seulement | `10GiB` |
| Timeout | Délai d'expiration de connexion | `10s` |

La mémoire accepte un pourcentage car RabbitMQ rapporte `mem_used` et le watermark élevé
(`mem_limit`) par nœud, donc « 80 % du watermark » est un ratio calculable. Le disque
n'accepte qu'une taille en octets : l'API de gestion rapporte `disk_free` et le watermark bas
mais jamais la taille totale du volume, donc il n'y a pas de dénominateur pour calculer un
pourcentage.

Dans un cluster, le pire nœud décide du statut du contrôle : un dépassement critique sur
n'importe quel nœud fait échouer le contrôle, un dépassement avertissement (sans dépassement
critique nulle part) le met dans l'état d'avertissement ambre, qui compte comme disponible et
n'ouvre jamais d'incident. Les métriques sont enregistrées à chaque exécution en mode
management, avec ou sans seuils configurés, pour qu'un contrôle obtienne gratuitement un
historique mémoire/disque.

Les seuils ne sont acceptés qu'en mode management — AMQP n'a aucune visibilité sur l'usage des
ressources d'un nœud.

Les appels à l'API de gestion ne suivent jamais une redirection : leur URL est construite
à partir de l'hôte et du port configurés, donc une redirection est inattendue, et la suivre
pourrait remettre les identifiants Basic auth à un autre hôte ou les renvoyer en `http` en
clair. Une réponse de redirection fait échouer l'appel avec son code de statut.

### MQTT {#mqtt}

Surveillez la connectivité d'un broker MQTT via abonnement.

**Format d'URL :**
```
mqtt://hostname:1883
mqtts://hostname:8883  # With TLS
```

| Option | Description | Exemple |
|--------|-------------|---------|
| Hôte | Broker MQTT | `mqtt.example.com` |
| Port | Port MQTT | `1883` |
| Timeout | Délai d'expiration de connexion | `10s` |
| TLS | Se connecter via TLS (port par défaut 8883) | `true` |
| Vérifier le certificat TLS (`verifySsl`) | `false` accepte un certificat auto-signé | `false` |

Par défaut, le contrôle publie un message de test sur `topic` et attend qu'il revienne.

Le **mode abonnement** (`mode: subscribe`) lit les messages propres d'un appareil : il
s'abonne à
`topic` (jokers autorisés), publie `requestPayload` sur `requestTopic` si défini, et juge le
premier message qu'il accepte.

| Option | Description | Exemple |
|--------|-------------|---------|
| `requestTopic` / `requestPayload` | Envoyés une fois abonné, pour faire publier son état par l'appareil | `device/SN/request` |
| `waitForPath` | Ignorer les messages qui ne sont pas du JSON ou qui manquent ce JSONPath | `$.print.gcode_state` |
| `jsonPathAssertions` | L'arbre d'assertions du contrôle HTTP, appliqué au message | `$.state` eq `online` |
| `outputPaths` | JSONPaths dont les valeurs sont gardées par chaque résultat, à la place du message entier | `[$.state, $.battery]` |

Aucun message accepté avant le timeout est un timeout ; une assertion en échec est
indisponible. Voir [Imprimantes 3D](../guides/3d-printers.md) pour un exemple complet.

**Plusieurs assertions.** Pour exiger plusieurs conditions à la fois, placez-les dans un groupe
`and` : le message ne passe que si chaque enfant passe (`or` en demande un seul). Dans le
formulaire, **Ajouter une assertion** sous une première assertion les met toutes deux dans un
groupe ET, et le sélecteur du groupe le change en OU.

```yaml
jsonPathAssertions:
  type: and
  children:
    - { type: assertion, path: "$.print.gcode_state", operator: neq, value: FAILED }
    - { type: assertion, path: "$.print.nozzle_temper", operator: lt, value: "300" }
```

Les valeurs gardées avec `outputPaths` partagent un budget de 8 KiB, comme le message brut
qu'elles remplacent : un chemin garde au plus 100 correspondances, une valeur qui ne tient pas
devient `…(truncated)`, et le résultat porte alors `valuesTruncated: true`.

**Limite de taille de message :** dans les deux modes, un message de plus de 1 MiB rend le
contrôle indisponible avec
« the broker sent a message larger than the 1 MiB limit ». Le contrôle le refuse avant de le
lire, pour qu'un broker ne puisse pas épuiser la mémoire du worker. Les messages d'état
d'appareil font quelques KiB.

**Broker depuis une intégration MQTT** (`connectionUid`) : au lieu de ses propres réglages de
broker, un
contrôle peut nommer une [intégration MQTT](../configuration/notifications.md#mqtt) de son
organisation. Dix contrôles sur un broker partagent alors un seul jeu de réglages, et un
changement de mot de passe se fait une fois.

```yaml
type: mqtt
config:
  connectionUid: 0190c0de-0000-7000-8000-000000000001
  mode: subscribe
  topic: zigbee2mqtt/kitchen-sensor
```

- `connectionUid` remplace `host`, `port`, `username`, `password`, `tls` et `verifySsl` :
  le définir avec l'un d'eux est refusé. `topic`, `mode`, `timeout`, les options du mode
  abonnement
  et `tunnelCheckUid` restent sur le contrôle.
- L'URL du broker de l'intégration donne l'hôte, le port (1883, ou 8883 pour `mqtts://`) et
  TLS ; son nom d'utilisateur, son mot de passe et « Sauter la vérification du certificat TLS »
  s'appliquent aussi. Son identifiant client, ses topics, son QoS et son option retain ne sont
  pas utilisés : le contrôle garde son propre identifiant client aléatoire.
- Les réglages sont lus à chaque exécution, donc un changement sur l'intégration s'applique à
  la prochaine exécution. Le mot de passe n'apparaît jamais dans la configuration du contrôle,
  et est masqué dans ses résultats.
- Enregistrer exige une intégration MQTT activée de l'organisation du contrôle. Si
  l'intégration est désactivée ensuite, ou que la politique d'intégration du déploiement
  interdit le type `mqtt`, chaque exécution rapporte une erreur. Une intégration utilisée par
  des contrôles ne peut pas être supprimée : l'API répond `409` et les nomme.
- Les contrôles tournent aussi sur les agents : les réglages voyagent scellés vers l'agent.
- Sur le service hébergé, l'URL du broker d'une intégration doit être une adresse publique,
  pour qu'un broker sur un réseau privé ne puisse pas être une intégration. Un tel contrôle
  garde ses propres réglages d'hôte et tourne sur un agent.
- `sp checks validate` applique la règle d'exclusivité hors ligne ; l'existence de
  l'intégration n'est vérifiée que par `POST /api/v1/orgs/:org/checks/validate`, comme pour
  les références `${param:}`.

**Utilisable par d'autres contrôles** (`shareConnection: true`) fait que le contrôle garde sa
connexion au
broker ouverte entre les exécutions, au lieu d'en ouvrir une nouvelle à chaque fois. Chaque
exécution sonde alors le
broker sur cette connexion, et rapporte `connectionReused`, `connectedSince` et le nombre de
[contrôles écoutant](#mqtt-listening) attachés à elle (`attachedChecks`). La connexion est
réouverte quand elle tombe, quand les réglages du contrôle changent, ou quand le contrôle
n'a pas tourné pendant deux périodes.

| Contrainte | Détail |
|------------|--------|
| Régions | Seulement les régions des workers propres de SolidPing. Un contrôle qui tourne sur une [localisation privée](./private-locations.md) ne peut pas encore partager sa connexion |
| Identifiant client | Laissé vide, SolidPing en génère un par connexion. Un `clientId` fixe ne fonctionne qu'avec une seule région : un broker autorise une connexion par identifiant client |
| Broker depuis une intégration | Se combine avec `connectionUid` : un changement sur l'intégration réouvre la connexion à la prochaine exécution |
| Suppression, ou désactivation de l'option | Refusé tant que des contrôles écoutant utilisent le contrôle : déplacez ou supprimez-les d'abord |

### Écoute MQTT {#mqtt-listening}

Un contrôle passif (`mqtt-listen`) qui alerte quand un topic reste silencieux : « aucun message sur
`sensors/boiler/temperature` depuis 15 minutes ». Il n'a pas de réglages de broker propres. Il
écoute sur la connexion d'un [contrôle MQTT](#mqtt) dont **Utilisable par d'autres contrôles**
est activé, son
**contrôle broker**, pour qu'une connexion par région serve jusqu'à 200 contrôles écoutant.

Le guide [Alerte quand un topic MQTT devient silencieux](../guides/mqtt-silent-topic.md) en
monte un pas à pas, avec une capture d'écran de chaque situation.

| Option | Description | Exemple |
|--------|-------------|---------|
| `brokerCheckUid` | Le contrôle MQTT par lequel il écoute (même organisation, `shareConnection` activé) | - (requis) |
| `topic` | Filtre de topic, `+` et `#` autorisés | `sensors/+/temperature` |
| Période | Le plus long silence toléré | `15m` |
| `waitForPath` | Ignorer les messages qui ne sont pas du JSON ou qui manquent ce JSONPath | `$.temperature` |
| `jsonPathAssertions` | L'arbre d'assertions du contrôle HTTP, appliqué à chaque message accepté | `$.temperature` lt `90` |
| `outputPaths` | JSONPaths dont les valeurs sont gardées par chaque résultat, à la place du message entier | `[$.temperature]` |
| `countRetained` | Compter un message retained comme un message. Désactivé par défaut : un broker le rejoue à chaque nouvel abonnement, quel que soit son âge | `false` |

Comme un [contrôle heartbeat](#heartbeat), un contrôle écoutant n'a pas de régions et son
historique comporte deux
sortes de lignes : un **signal** chaque fois que son contrôle broker tourne et qu'un message
est arrivé depuis l'exécution précédente (le dernier message, son heure `receivedAt` et
`messagesSinceLastSignal`), et le **verdict** que SolidPing écrit une fois par période :

| Situation | Statut | Message |
|-----------|--------|---------|
| Un message est arrivé dans la période | disponible | `Message on time` |
| Le dernier message a échoué ses assertions | indisponible | `Last message failed its assertions` |
| Pas encore de message, mais la connexion écoute depuis moins de la période | disponible | `Listening on <topic>` |
| Silence depuis plus de la période | indisponible | `No message on <topic> for <duration>` |
| Rien n'écoute | erreur | `Not listening: <reason>` |

**Timings.** Un message est enregistré à la prochaine exécution du contrôle broker, pas quand
il arrive, donc :

- un topic compte comme silencieux après la période du contrôle écoutant **plus une période du
  contrôle broker**. Le verdict est écrit une fois par période, donc le contrôle passe
  indisponible au premier verdict après cela : avec une période de 15 minutes et un contrôle
  broker chaque minute, entre 16 et 31 minutes après le dernier message. Un message qui arrive
  remet le contrôle disponible à la prochaine exécution du contrôle broker ;
- comme tout contrôle, il affiche alors **Validating** et ouvre son [incident](./incidents.md)
  quand
  le silence dure la période de confirmation (2 minutes par défaut) ;
- un nouveau contrôle qui n'a jamais reçu de message reste en attente pendant ses deux
  premières périodes, comme un [contrôle heartbeat](#heartbeat) ;
- gardez la période d'écoute au moins trois fois la période du contrôle broker. Le formulaire
  avertit quand c'est plus serré ;
- le silence est compté depuis le moment où la connexion a commencé à écouter le topic, pour
  qu'un nouveau
  contrôle, ou une connexion qui vient d'être réouverte, ait une période complète avant
  d'alerter.

**Not listening** est un résultat `error`, jamais le message de silence : SolidPing ne peut pas
savoir si l'appareil est silencieux quand il n'écoute pas. Il est rapporté quand le contrôle
broker est en pause, supprimé, indisponible, a cessé de tourner ou ne partage plus sa
connexion, et la raison est dans le message. Comme tout contrôle en échec, le contrôle
écoutant affiche alors Indisponible et ouvre son propre incident. Pour être pagé une fois,
pour le broker, quand il passe indisponible, faites dépendre chaque contrôle écoutant de son
contrôle broker via [check-dependencies](./check-dependencies.md).

Un contrôle broker avec plusieurs régions écoute une fois par région, et un message entendu par
n'importe laquelle compte. Les messages aller-retour que les contrôles MQTT publient sont
ignorés par les contrôles écoutant, pour qu'un filtre aussi large que `#` ne reste pas
disponible à cause des sondes propres de SolidPing.

Métriques Prometheus : `solidping_broker_connections{state}`,
`solidping_broker_connections_opened_total`, `solidping_broker_messages_total`,
`solidping_broker_signals_total` et `solidping_broker_takeovers_total` (une connexion gardée
déplacée vers un autre worker).

## Téléphonie {#telephony}

### SIP (VoIP) {#sip-voip}

Surveillez des serveurs SIP utilisés pour la voix/VoIP, soit en vérifiant la joignabilité avec
un ping `OPTIONS`, soit en vérifiant qu'un utilisateur peut s'enregistrer (`REGISTER` avec
authentification digest).

**Format d'adresse :**
```
host:port
udp://host:5060
tcp://host:5060
tls://host:5061
```

| Option | Description | Défaut |
|--------|-------------|---------|
| Hôte | Nom d'hôte ou IP du serveur SIP | - (requis) |
| Port | Port SIP | `5060` (UDP/TCP), `5061` (TLS) |
| Transport | `udp`, `tcp`, ou `tls` | `udp` |
| Mode | `options` (ping) ou `register` (auth) | `options` |
| Domaine | Domaine SIP pour les en-têtes From/To | comme l'hôte |
| Nom d'utilisateur | Nom d'utilisateur SIP (requis pour register) | - |
| Mot de passe | Mot de passe SIP pour l'auth digest (register) | - |
| Expect Status | Codes de statut SIP acceptés pour OPTIONS (p. ex. `200,405`) | - |
| TLS Verify | Vérifier le certificat du serveur (transport TLS) | `false` |
| Timeout | Délai d'expiration de la requête (max `60s`) | `5s` |

- Le **mode OPTIONS** réussit quand le serveur renvoie un code de statut SIP valide
  (correspondant à `expect_status` si défini).
- Le **mode REGISTER** exécute la séquence standard challenge/réponse en deux étapes et ne
  réussit que sur un `200 OK` final.

### NTP (serveur de temps) {#ntp-time-server}

Surveillez un serveur de temps NTP. Contrairement à une simple sonde de joignabilité UDP/123,
ce vérificateur envoie une vraie requête NTP et juge le serveur **comme horloge** : il confirme
que le serveur renvoie une réponse valide et se déclare sain (stratum, indicateur de saut, et
distance racine, via l'auto-rapport du serveur — aucune confiance dans l'horloge du worker).
Deux seuils facultatifs à activation volontaire permettent d'alerter aussi sur le décalage
d'horloge mesuré et sur la profondeur de stratum du serveur.

| Option | Description | Défaut |
|--------|-------------|---------|
| Hôte | Nom d'hôte ou IP du serveur NTP | - (requis) |
| Port | Port UDP NTP | `123` |
| Version | Version du protocole NTP (`3` ou `4`) | `4` |
| Timeout | Délai d'expiration de la requête (max `60s`) | `5s` |
| Décalage avertissement (ms) | Marquer **avertissement** quand le décalage d'horloge absolu dépasse cela. `0` = désactivé | désactivé |
| Décalage critique (ms) | Marquer **indisponible** quand le décalage d'horloge absolu dépasse cela. Doit être ≥ Décalage avertissement. `0` = désactivé | désactivé |
| Stratum maximal | Marquer **indisponible** quand le stratum du serveur dépasse cela (`1`–`15`). `0` = désactivé | désactivé |

- **Verdict par défaut** = joignable **et** le serveur rapporte une horloge utilisable. Un
  Kiss-o'-Death (stratum 0), un serveur non synchronisé (stratum 16), un indicateur de saut
  `LeapNotInSync`, ou une distance racine hors plage donnent tous **indisponible**.
- **Le décalage d'horloge est mesuré par rapport à l'horloge propre du worker.** Un worker dont
  l'horloge est elle-même décalée rapportera un décalage trompeur, donc les seuils de décalage
  sont à activation volontaire plutôt que le verdict par défaut — gardez cela à l'esprit quand
  vous tournez sur une flotte de workers distribuée.
- Métriques exposées : décalage d'horloge, RTT, stratum, délai racine, dispersion racine,
  distance racine, intervalle de poll, et précision.

:::note Sortie réseau
NTP utilise le **port UDP 123 sortant**, fréquemment bloqué par les pare-feux de sortie. Un
chemin bloqué se manifeste de façon déterministe comme `down`/`timeout`.
:::

## Infrastructure {#infrastructure}

### SNMP {#snmp}

Surveillez des appareils via le protocole SNMP.

| Option | Description | Exemple |
|--------|-------------|---------|
| Hôte | Appareil cible | `switch.example.com` |
| Community | Chaîne de communauté SNMP | `public` |
| OID | Identifiant d'objet | `1.3.6.1.2.1.1.1.0` |
| Version | Version SNMP | `2c` |
| Timeout | Délai d'expiration de connexion | `10s` |

### Docker {#docker}

Surveillez la connectivité d'un daemon Docker distant.

:::note Localisations privées uniquement sur SolidPing Cloud
Sur SolidPing Cloud (SaaS), un contrôle docker doit tourner depuis l'une des
[localisations privées](./private-locations.md) de votre organisation — un agent dans votre
propre réseau. Une région partagée SolidPing n'exécute jamais un contrôle docker : son
worker remettrait sinon le socket Docker de son propre hôte à l'organisation qui place le
contrôle. Pointez le contrôle vers votre localisation privée et il fonctionne exactement
comme tout autre type de contrôle là. SolidPing auto-hébergé n'est pas concerné — surveiller
le daemon local est la fonctionnalité là.
:::

**Format d'URL :**
```
docker://hostname:2375
```

| Option | Description | Exemple |
|--------|-------------|---------|
| Hôte | Daemon Docker | `docker.example.com` |
| Port | Port de l'API Docker | `2375`, `2376` (TLS) |
| TLS | Activer TLS | `true` / `false` |
| Timeout | Délai d'expiration de connexion | `10s` |

**Mode daemon.** Laissez `containerName` et `containerId` vides et le contrôle
ping le daemon Docker lui-même (`/_ping`) : il est disponible quand le daemon répond, et
la sortie porte la version d'API et le type d'OS du daemon, plus une métrique
`ping_time_ms`. C'est le parent naturel de vos contrôles par conteneur : faites dépendre chaque
contrôle de conteneur d'un contrôle « Docker daemon », et un redémarrage Docker déclenche une
seule alerte au lieu d'une par conteneur. Le nom et le slug par défaut sont
`Docker daemon` et `docker-daemon`. Le mode daemon atteint le socket via le
client docker, donc `/var/run/docker.sock` n'a **pas** besoin d'être dans
`checkers.unix_socket_paths` (ne l'y mettez jamais) ; les mêmes règles de sortie s'appliquent
que pour un contrôle de conteneur.

**Liste blanche des sockets Docker.** Un contrôle docker (mode daemon ou conteneur) atteint
son hôte `unix://` via le client docker, pas via
`checkers.unix_socket_paths`, donc il a sa propre liste :
`checkers.docker_socket_paths` (`SP_CHECKERS_DOCKER_SOCKET_PATHS`,
séparées par virgules). Elle vaut par défaut `/var/run/docker.sock,/run/docker.sock`, et
utilise les mêmes règles que `checkers.unix_socket_paths` : un chemin exact, ou un préfixe de
dossier terminé par `/`. Un hôte `unix://` hors de la liste est refusé à l'enregistrement (sur
les régions que ce serveur exécute) et à l'exécution, avec un résultat indisponible nommant le
réglage ; définissez la variable à une chaîne vide pour refuser tout hôte `unix://`. Un [agent
de localisation privée](./private-locations.md) applique sa propre liste. Pour Docker rootless
ou Podman, ajoutez leurs sockets, par exemple
`/run/user/1000/docker.sock` (Docker rootless), `/run/podman/podman.sock`
(Podman rootful) ou `/run/user/1000/podman/podman.sock` (Podman rootless).
La découverte de conteneurs applique la même liste à ses endpoints `unix://`.
`containerName` doit être un nom de conteneur Docker
(`[a-zA-Z0-9][a-zA-Z0-9_.-]*`, éventuellement avec un `/` devant) et `containerId`
un identifiant de conteneur hexadécimal.

**Socket local dans un conteneur.** L'hôte par défaut est
`unix:///var/run/docker.sock`. L'image SolidPing tourne sous l'uid `65532`, et le
socket de l'hôte appartient généralement à `root:docker` avec le mode `0660`, donc le monter
ne suffit pas : le contrôle échoue avec `permission denied`. Ajoutez le groupe du socket au
conteneur (serveur ou [agent de localisation privée](./private-locations.md#docker-checks-through-the-local-socket)) :

```bash
stat -c %g /var/run/docker.sock   # e.g. 988
```

```yaml
services:
  solidping:
    volumes:
      - /var/run/docker.sock:/var/run/docker.sock:ro
    group_add:
      - "988"
```

Avec `docker run`, utilisez `--group-add 988`.

### Analyse LAN {#lan-scan}

*Depuis v0.73.* Un contrôle `lan-scan` liste les hôtes d'une plage réseau et
les ports qu'ils ont ouverts, et suggère un contrôle pour chacun : un ping pour
un hôte qui répond à l'ICMP, un contrôle HTTP ou TCP pour chaque port d'un
service connu. Il remplace les analyses de découverte LAN. Une exécution ne
sonde rien : il est up quand la plage peut être analysée là où le contrôle
s'exécute, down avec la raison sinon. C'est le listage qui sonde le réseau,
une tranche de 128 adresses par page, 64 sondes à la fois, une seconde par
sonde. Voir [Découverte](./discovery.md).

| Champ | Type | Requis | Description |
|-------|------|--------|-------------|
| `cidrs` | string[] | Oui | CIDRs IPv4 à lister, jusqu'à 16 777 216 adresses en tout |
| `ports` | int[] | Non | Ports TCP sondés sur chaque hôte, 32 au plus. Défaut : les ports des services courants |
| `discovery` | object | Non | Quand et comment la plage est listée : voir [Découverte](./discovery.md#discovery-settings) |

```json
{
  "cidrs": ["192.168.1.0/24"],
  "ports": [22, 80, 443],
  "discovery": { "schedule": "periodic", "period": "1h" }
}
```

Sur un [agent de localisation privée](./private-locations.md), un listage LAN
ne s'exécute que si l'agent a été démarré avec `SP_AGENT_DISCOVERY_ENABLED=true`
et que la plage est incluse dans `SP_AGENT_DISCOVERY_CIDRS`. Un contrôle hors de
ces limites est down, avec la raison. Sous une
[politique de sortie](../configuration/egress-policy.md) qui refuse les cibles
privées, le contrôle est down aussi : le serveur n'analyse pas les réseaux. Un
hôte doit être manqué par 4 listages complets consécutifs avant de compter comme
parti (`goneAfter`), car les appareils vont et viennent. Les contrôles promus
depuis un hôte sont autonomes : l'état de l'analyse ne dit rien d'eux.

### Unité systemd {#systemd}

Rapportez l'état d'une unité systemd (un service, un timer, un socket, un montage...)
de l'hôte sur lequel SolidPing tourne : un service qui n'écoute sur rien de joignable depuis
le réseau peut quand même être surveillé. Le contrôle exécute
`systemctl show <unit> --property=LoadState,ActiveState,SubState,Result,ActiveEnterTimestamp`,
ce qui ne requiert pas root.

| Option | Description | Exemple |
|--------|-------------|---------|
| `unit` | Nom de l'unité (requis). Lettres, chiffres et `:_.@-` seulement, au plus 256 caractères. Un nom sans suffixe de type d'unité se voit ajouter `.service` | `nginx`, `app@1.service`, `backup.timer` |
| `expected_state` | `active` (défaut) ou `inactive` (l'unité ne doit pas tourner) | `active` |
| `timeout` | Délai d'expiration systemctl, jusqu'à `30s` (défaut `5s`) | `5s` |

Avec `expected_state: active`, le contrôle est disponible quand l'unité est `active`,
`activating` (une unité redémarrant sous `Restart=` n'est pas une panne) ou
`reloading`, et indisponible quand elle est `failed`, `inactive` ou `deactivating`.
`inactive` inverse cela. Une unité que systemd ne connaît pas (`LoadState=not-found`)
est toujours indisponible, avec la sortie « unit not found ».

La sortie montre `state` (`ActiveState/SubState`, p. ex. `active/running` ou
`failed/failed`) et `result` (le `Result` de systemd, p. ex. `exit-code`). Métrique :
`active_since_s`, les secondes depuis que l'unité est devenue active.

```json
{ "type": "systemd", "config": { "unit": "nginx" } }
```

Le contrôle lit le systemd de l'hôte qui l'exécute, donc SolidPing doit tourner sur cet hôte
lui-même (le binaire, ou un service systemd). L'image conteneur
(distroless, aussi utilisée pour les agents de localisation privée) n'embarque pas
`systemctl` : une exécution de contrôle depuis un conteneur, ou depuis un hôte sans systemd,
se termine en erreur (« systemctl not found »), pas indisponible. Un conteneur ne voit les
unités de l'hôte que s'il a un binaire `systemctl` et le socket D-Bus de l'hôte
(`/run/dbus/system_bus_socket`) monté, donc installez plutôt l'agent comme binaire ou service
systemd sur l'hôte.

:::note Localisations privées uniquement sur SolidPing Cloud
Sur SolidPing Cloud (SaaS), un contrôle systemd doit tourner depuis l'une des
[localisations privées](./private-locations.md) de votre organisation installée sur
l'hôte, et une région partagée ne rapporte jamais sur son propre hôte. Un contrôle systemd ne
peut pas non plus tourner via un tunnel SSH.
:::

### Ressources de l'hôte {#host}

Rapportez l'usage disque, mémoire et CPU de l'hôte sur lequel SolidPing tourne, en natif :
pas d'exporter, pas de daemon SNMP. Toutes les options sont facultatives.

| Option | Description | Exemple |
|--------|-------------|---------|
| `diskPath` | Chemin dont le système de fichiers est mesuré. Défaut `/` (le disque système, généralement `C:\`, sous Windows) | `/var/lib`, `D:\` |
| `diskWarningPercent` / `diskCriticalPercent` | Seuils de % disque utilisé | `80` / `90` |
| `memoryWarningPercent` / `memoryCriticalPercent` | Seuils de % mémoire utilisée (total moins disponible) | `85` / `95` |
| `cpuWarningPercent` / `cpuCriticalPercent` | % de CPU occupé de tout l'hôte, échantillonné sur une seconde | `80` / `95` |

Un seuil est dépassé à `>=` : un seuil d'avertissement donne un statut avertissement, un
critique donne indisponible. Les pourcentages sont dans `(0, 100]` et l'avertissement doit
être sous le critique. Chaque métrique est stockée même sans seuil :
`disk_used_percent`, `disk_free_bytes`, `memory_used_percent`,
`memory_available_bytes` et `cpu_percent`. Le contrôle prend au moins une seconde
(l'échantillon CPU). Si une source ne peut pas être lue (un chemin manquant, un système non
pris en charge) le résultat est une erreur la nommant. Un contrôle surveille un chemin disque :
créez un contrôle par chemin.

```json
{ "type": "host", "config": { "diskPath": "/", "diskWarningPercent": 80, "diskCriticalPercent": 90, "cpuCriticalPercent": 95 } }
```

- **Conteneurs, disque.** Dans un conteneur, `/` est le système de fichiers overlay. Montez le
  chemin de l'hôte en lecture seule (p. ex. `-v /:/host:ro`) et mettez `diskPath` à `/host`.
- **Conteneurs, mémoire et CPU.** `/proc` est celui de l'hôte sous Docker ordinaire, mais un
  runtime qui virtualise `/proc` (lxcfs) montre les limites du conteneur.
- **Agents Kubernetes.** Les chiffres sont ceux du nœud, pas du pod.
- **macOS.** Le % mémoire utilisée reste élevé par conception (le système garde la RAM pleine
  de cache) : mettez les seuils mémoire en conséquence ou laissez-les non définis.
- **Windows.** `diskPath` est un chemin de lecteur ou de dossier tel que `D:\`.

:::note Localisations privées uniquement sur SolidPing Cloud
Sur SolidPing Cloud (SaaS), un contrôle host doit tourner depuis l'une des localisations
[privées](./private-locations.md) de votre organisation installée sur l'hôte, et une région
partagée ne rapporte jamais sur son propre hôte. Un contrôle host ne peut pas non plus tourner
via un tunnel SSH.
:::

### Serveur de jeu A2S (Source / Steam) {#a2s-game-server-source--steam}

Interrogez des serveurs de jeux à moteur Source et Steam avec le protocole A2S de Valve
(`A2S_INFO`).

| Option | Description | Exemple |
|--------|-------------|---------|
| Hôte | Adresse du serveur de jeu | `game.example.com` |
| Port | Port de requête | `27015` |
| Timeout | Délai d'expiration de connexion | `10s` |

### Minecraft {#minecraft}

Surveillez des serveurs Minecraft (éditions Java et Bedrock), avec des seuils facultatifs de
nombre de joueurs.

| Option | Description | Défaut |
|--------|-------------|---------|
| Hôte | Nom d'hôte ou IP du serveur | - (requis) |
| Port | Port du serveur | `25565` (Java), `19132` (Bedrock) |
| Édition | `java` ou `bedrock` | `java` |
| Joueurs min | Alerter si moins de joueurs en ligne (0 = désactivé) | `0` |
| Joueurs max | Alerter si plus de joueurs en ligne (0 = désactivé) | `0` |
| Timeout | Délai d'expiration de la requête (max `30s`) | `10s` |

Le contrôle rapporte les joueurs en ligne, le maximum de joueurs, le MOTD et la version. Il
échoue si la requête échoue ou si le nombre de joueurs sort des bornes configurées.

### Pterodactyl {#pterodactyl}

*Depuis la v0.74.* Un contrôle `pterodactyl` surveille un panneau de serveurs de
jeu [Pterodactyl](https://pterodactyl.io) (ou un panneau Pelican, qui garde la
même API client) par son API client. Il ne fait que lire : il ne démarre,
n'arrête ni ne modifie jamais un serveur.

Créez une **clé d'API client** (`ptlc_…`) dans le panneau, sous *Compte*, puis
*Identifiants API*. Les clés d'application (`ptla_…`) sont refusées. La clé est
un secret : elle est chiffrée au repos et n'est plus jamais affichée.

| Champ | Type | Obligatoire | Description |
|-------|------|-------------|-------------|
| `url` | string | Oui | URL du panneau, comme `https://panel.acme.com` |
| `apiKey` | string | Oui | Clé d'API client, secrète |
| `server` | string | Non | Identifiant du serveur, les 8 caractères de son adresse dans le panneau. Vide : le contrôle surveille le panneau lui-même |
| `maxCpuPercent` | int | Non | Avertit au-delà de cette part de la limite CPU du serveur (0 = désactivé) |
| `maxMemoryPercent` | int | Non | Avertit au-delà de cette part de la limite mémoire du serveur (0 = désactivé) |
| `maxDiskPercent` | int | Non | Avertit au-delà de cette part de la limite disque du serveur (0 = désactivé) |
| `timeout` | durée | Non | Délai de chaque appel, `30s` au plus. Par défaut `10s` |
| `discovery` | object | Non | Mode panneau seulement : lister les serveurs que la clé voit, voir [Découverte](./discovery.md#discovery-settings) |

**Mode panneau** (sans `server`). Le contrôle est en service quand le panneau
répond et accepte la clé, et indique combien de serveurs la clé voit. Activez
la découverte pour les lister : chaque serveur est suggéré comme un contrôle de
serveur sur le même panneau (il dépend du contrôle du panneau) et, quand son egg
indique le jeu, comme un contrôle [Minecraft](#minecraft) ou
[A2S](#a2s-game-server-source--steam) sur son allocation par défaut (autonome :
les joueurs atteignent le jeu quoi que fasse le panneau). Les autres jeux n'ont
pas de contrôle de jeu, car leur port de requête n'est pas le port du jeu ; le
contrôle de serveur les couvre quand même. Un contrôle de serveur promu depuis
le listage reprend la clé d'API du contrôle du panneau. Cela ne marche que si
la clé a été stockée par le serveur : une clé chiffrée dans le navigateur pour
un emplacement privé ne peut pas être copiée, et le contrôle de serveur se crée
alors à la main.

**Mode serveur** (`server` renseigné). L'état que rapporte le panneau décide :

| Le panneau rapporte | Résultat |
|---|---|
| `running` | en service, ou avertissement quand un seuil de consommation est dépassé |
| `starting`, installation, transfert, restauration d'une sauvegarde, nœud en maintenance | avertissement |
| `stopping`, `offline`, suspendu, installation échouée | en panne |

Le contrôle enregistre le CPU (en pourcentage d'un cœur), la mémoire et le
disque utilisés et la durée de fonctionnement comme métriques. Une ressource
sans limite dans le panneau n'est jamais comparée à son seuil.

```json
{
  "url": "https://panel.acme.com",
  "apiKey": "ptlc_...",
  "server": "1a2b3c4d",
  "maxMemoryPercent": 90
}
```

### Ligne Freebox (xDSL / FTTH) {#freebox-line-xdsl--ftth}

Surveillez la qualité d'une ligne haut débit Freebox (xDSL ou FTTH) via l'API Freebox OS. Le
contrôle se connecte via une **connexion d'intégration Freebox** stockée plutôt qu'une adresse
directe.

| Option | Description | Défaut |
|--------|-------------|---------|
| Connexion | Référence à une connexion d'intégration `freebox` | - (requis) |
| Type de lien | `xdsl` ou `ftth` | - (requis) |
| Taux de synchro min (descendant) | Taux de synchronisation descendant minimal, kbps (xDSL) | `0` (désactivé) |
| Marge SNR min (descendante) | Marge SNR descendante minimale, dB (xDSL) | `0` (désactivé) |
| Atténuation max | Atténuation descendante maximale, dB (xDSL) | `0` (désactivé) |
| Erreurs CRC max | Erreurs CRC maximales par exécution (xDSL) | `0` (désactivé) |
| Puissance RX min / max | Bornes de puissance optique reçue, mW (FTTH) | `0` (désactivé) |

Le contrôle rapporte les taux de synchro, le SNR, l'atténuation, les comptes CRC (xDSL) ou la
puissance optique et les détails SFP (FTTH), et échoue quand le WAN est indisponible, que le
lien n'est pas synchronisé, ou qu'un seuil configuré est violé.

### Kubernetes (santé des réplicas de workload) {#kubernetes-workload-replica-health}

Surveillez la santé des réplicas d'un workload Kubernetes — l'analogue structurel de la façon
dont le contrôle Docker reflète le HEALTHCHECK d'un conteneur. Le contrôle se connecte via une
**connexion de cluster Kubernetes** stockée (une intégration de type `kubernetes`)
référencée par UID, jamais un identifiant en ligne.

| Option | Description | Défaut |
|--------|-------------|---------|
| Cluster | Référence à une connexion d'intégration `kubernetes` | - (requis) |
| Namespace | Namespace du workload | - (requis) |
| Kind | `Deployment` ou `ReplicaSet` | - (requis) |
| Nom | Nom du workload | - (requis) |
| Timeout | Délai d'expiration API par exécution (max 60 s) | `10s` |

**Sémantique de statut** (réplicas prêts vs souhaités) :

- **Disponible** — `readyReplicas == desiredReplicas` et `desiredReplicas > 0`.
- **Avertissement** — `0 < readyReplicas < desiredReplicas` (déploiement en cours ou partiellement dégradé), ou `desiredReplicas == 0` (volontairement réduit à zéro — remonté, pas pagé).
- **Indisponible** — `readyReplicas == 0` avec `desiredReplicas > 0`, un déploiement bloqué (Deployment `Progressing=False` / `ProgressDeadlineExceeded`), ou le workload n'existe plus.

Les sorties incluent le namespace, le kind, le nom, les images des conteneurs et les conditions
du workload ; les métriques incluent `desiredReplicas`, `readyReplicas`,
`availableReplicas`, `updatedReplicas` et `unavailableReplicas`.

#### Connexion de cluster {#cluster-connection}

Enregistrez un cluster une fois sous **Integrations → Kubernetes** (c'est une source de
données, pas un canal de notification). Trois modes d'authentification :

- **Serveur d'API + jeton** — une URL de serveur d'API plus un jeton bearer (typiquement un
  jeton de compte de service), éventuellement un certificat CA (ou sauter la vérification TLS).
- **Kubeconfig** — collez un kubeconfig complet qui résout vers un serveur d'API et des
  identifiants. Son entrée utilisateur doit porter des identifiants statiques (jeton,
  certificat client, nom d'utilisateur/mot de passe) : un kubeconfig dont l'utilisateur a un
  plugin d'identifiants `exec` ou un bloc `auth-provider` est rejeté à l'enregistrement et
  refusé à l'usage, car ceux-là font exécuter une commande au serveur. Générez plutôt un jeton
  de compte de service (`kubectl create token <sa>`).
- **In-cluster** — quand SolidPing lui-même tourne comme pod dans le cluster cible, il utilise
  le jeton de compte de service monté ; aucun identifiant n'est stocké. Désactivé sauf si
  l'opérateur définit `SP_K8S_ALLOW_IN_CLUSTER=true` (auto-hébergé seulement) : sans cela,
  enregistrer une connexion in-cluster est rejeté et une existante échoue à l'usage.

Le jeton / kubeconfig est stocké **chiffré** (AES-256-GCM) dans les réglages privés de la
connexion et n'est jamais renvoyé au tableau de bord. Utilisez **Test connection** pour
confirmer que les identifiants fonctionnent — il appelle l'endpoint `/version` du cluster.

#### RBAC requis {#required-rbac}

La connexion n'a besoin que d'un accès en lecture aux workloads surveillés. Liez un
`ClusterRole` en lecture seule au compte de service dont vous enregistrez le jeton :

```yaml
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRole
metadata:
  name: solidping-readonly
rules:
  - apiGroups: ["apps"]
    resources: ["deployments", "replicasets"]
    verbs: ["get", "list"]
---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRoleBinding
metadata:
  name: solidping-readonly
roleRef:
  apiGroup: rbac.authorization.k8s.io
  kind: ClusterRole
  name: solidping-readonly
subjects:
  - kind: ServiceAccount
    name: solidping
    namespace: solidping
```

#### Depuis un agent dans le cluster {#kubernetes-in-cluster}

Quand le serveur SolidPing ne peut pas joindre l'API du cluster (un endpoint privé), faites
tourner un [agent d'emplacement privé](./private-locations.md#kubernetes) dans le cluster et
épinglez le check à son emplacement. Le check définit `inCluster` au lieu de `clusterUid` :

```json
{ "inCluster": true, "namespace": "kube-system", "kind": "Deployment", "name": "coredns" }
```

L'agent utilise le compte de service de son propre pod : aucun jeton n'est créé, stocké ni
envoyé au serveur. Sur le Deployment de l'agent :

- définissez `serviceAccountName` sur le compte lié au `ClusterRole` ci-dessus ;
- définissez `SP_K8S_ALLOW_IN_CLUSTER=true`. Sans cela, l'agent refuse les checks in-cluster.
  Tout membre qui peut créer des checks sur cet emplacement peut alors lire ce que lit le compte
  de service : gardez-le en lecture seule.

La découverte fonctionne de la même façon, et les checks qu'elle suggère sont aussi in-cluster.
Un check qui nomme une connexion de cluster (`clusterUid`) ne peut pas tourner sur un
emplacement privé : les identifiants de la connexion restent sur le serveur.

> La découverte Kubernetes (énumérer les workloads automatiquement) s'appuie sur cette même
> connexion et a de plus besoin de `get`/`list` sur `services`, `endpoints` et `ingresses`
> (et `nodes`) ; accordez-les aussi si vous comptez l'utiliser.

## Métriques {#metrics}

### Métrique Prometheus {#prometheus-metric}

Alertez sur un **nombre qu'une cible rapporte sur elle-même** plutôt que sur le fait qu'elle
répond. Tout autre type de contrôle répond « est-il disponible ? » ; celui-ci répond « la valeur
est-elle encore acceptable ? » — une profondeur de file, une jauge de disque libre, un compte
de descripteurs de fichiers ouverts, un taux d'erreur. Il fonctionne contre tout endpoint qui
parle le format d'exposition texte Prometheus (la plupart des services Go, Java, Python et
Rust en exposent un à
`/metrics`), et contre un serveur Prometheus lui-même via PromQL. Aucune pile Prometheus +
Alertmanager n'est requise.

| Option | Description | Défaut |
|--------|-------------|---------|
| URL | Endpoint de métriques (scrape) ou URL de base du serveur Prometheus (promql) | - (requis) |
| Mode | `scrape` ou `promql` | `scrape` |
| Métrique | Nom de série à sélectionner (mode scrape) | - (requis en `scrape`) |
| Labels | Paires label/valeur que la série doit porter (correspondance sous-ensemble, mode scrape) | aucun |
| Requête | Requête instantanée PromQL (mode promql) | - (requis en `promql`) |
| Opérateur | `>`, `>=`, `<`, `<=`, `==`, `!=` | `>` |
| Valeur avertissement | Seuil qui donne **Warning** (ambre, compte comme disponible, ne page jamais) | non défini |
| Valeur critique | Seuil qui donne **Down** (page) | non défini |
| Match | Que faire quand plusieurs séries correspondent : `single`, `min`, `max`, `sum`, `avg` | `single` |
| En absence | Statut quand rien ne correspond : `down`, `warning`, `up` | `down` |
| En-têtes | En-têtes de requête supplémentaires (bearer / basic auth) | aucun |
| Timeout | Délai d'expiration de la requête par exécution (max 60 s) | `15s` |

Au moins l'une de **Valeur avertissement** / **Valeur critique** doit être définie. `0` est un
seuil parfaitement légal — « alerter quand les emplacements libres atteignent 0 » s'écrit
`warningValue: 0`, et il est honoré comme un vrai seuil, pas lu comme « non défini ».

#### Modes {#modes}

**`scrape`** récupère l'URL, analyse le format d'exposition et choisit la série nommée par
**Métrique** dont les labels contiennent chaque paire label/valeur configurée (des labels en
plus sur la série conviennent). Histogrammes et summaries ne demandent pas de traitement
particulier : adressez-les via les noms de séries aplatis qu'expose Prometheus lui-même —
`<name>_sum`, `<name>_count`, `<name>_bucket` (avec un label `le`), ou
`<name>` avec un label `quantile`.

```json
{
  "url": "https://app.example.com/metrics",
  "mode": "scrape",
  "metric": "process_open_fds",
  "labels": { "instance": "app-1" },
  "operator": ">",
  "warningValue": 800,
  "criticalValue": 1000
}
```

**`promql`** traite l'URL comme une URL de base de serveur Prometheus et exécute une requête
instantanée contre `{url}/api/v1/query`. Les résultats scalaire et vecteur instantané sont
acceptés ; un **résultat matrice (plage) est rejeté** — une plage renvoie une série de points
dans le temps, pas une valeur courante unique, donc utilisez une requête instantanée.

```json
{
  "url": "https://prometheus.example.com",
  "mode": "promql",
  "query": "sum(rate(http_requests_total{code=~\"5..\"}[5m]))",
  "operator": ">",
  "warningValue": 1,
  "criticalValue": 10
}
```

#### Sémantique des seuils {#threshold-semantics}

Le contrôle se déclenche quand `value <operator> threshold` est vrai :

- **Critique dépassé → Down** (page, ouvre un incident).
- Sinon **avertissement dépassé → Warning** (ambre ; compte comme disponible pour la
  disponibilité,
  s'agrège en Dégradé, n'ouvre **pas** d'incident).
- Sinon **Disponible**.

Un contrôle avec seulement une **Valeur avertissement** est valide et ne peut jamais paguer —
le même contrat que `warningDays` sur les contrôles [Domaine](#domain-expiration) et
[SSL](#ssltls-certificate). Utilisez-la pour « je veux voir cela, pas être réveillé par cela ».

L'opérateur oriente les seuils. Pour `>` / `>=` (quelque chose qui grossit trop), Critique doit
être **supérieur ou égal à** Avertissement. Pour `<` / `<=` (quelque chose qui rétrécit trop)
l'ordre s'inverse — c'est la forme disque libre :

```json
{
  "url": "https://app.example.com/metrics",
  "mode": "scrape",
  "metric": "node_filesystem_avail_bytes",
  "labels": { "mountpoint": "/" },
  "operator": "<",
  "warningValue": 10737418240,
  "criticalValue": 2147483648
}
```

Ce contrôle avertit sous 10 GiB libres et page sous 2 GiB. `==` et `!=` n'acceptent qu'une
**Valeur critique** — il n'y a pas d'ordre entre deux cibles d'égalité, donc un niveau
d'avertissement n'aurait pas de sens et est rejeté à la validation.

#### Plusieurs séries correspondantes {#multiple-matching-series}

Par défaut (`match: single`), un sélecteur qui correspond à plus d'une série est un résultat
d'erreur, pas un choix silencieux — un sélecteur ambigu est un bug de configuration, et deviner
noterait une série arbitraire. Resserrez le sélecteur avec des labels, ou choisissez une
agrégation explicite : `min`, `max`, `sum` ou `avg`.

#### Métriques absentes {#missing-metrics}

`onMissing` décide ce que signifie une métrique absente (ou un vecteur PromQL vide).
Le défaut est `down` : une métrique disparue signifie généralement que la cible est cassée,
pas saine. Utilisez `warning` quand la métrique est censée être absente occasionnellement, ou
`up` quand son absence est vraiment normale.

#### Compteurs et taux {#counters-and-rates}

Ce contrôle lit la valeur exposée, là, maintenant. Il n'effectue **aucun calcul de taux côté
client** — un taux exige un état entre les exécutions, ce qui est explicitement hors périmètre.
Un compteur brut (`http_requests_total`) ne fait que croître, donc le seuiller directement est
rarement ce que vous voulez. Pour les taux, utilisez le mode `promql` et laissez Prometheus
faire le travail : `rate(http_requests_total[5m])`.

#### Graphiques {#graphing}

Chaque exécution enregistre la valeur résolue comme métrique `value`, pour que la page du
contrôle graphique le nombre surveillé dans le temps et l'agrège comme toute métrique de
latence — cet historique est la moitié de l'intérêt du type de contrôle.

#### Limites {#limits}

Les réponses de scrape sont plafonnées à **5 Mo**. Un corps plus grand est **refusé** avec une
erreur explicite nommant le plafond — jamais tronqué : un corps d'exposition à moitié lu
s'analyse quand même, et serait alors noté comme une valeur fausse mais plausible. Si votre
sortie `/metrics` est si grosse, resserrez l'endpoint ou passez au mode `promql`, où la
requête borne la réponse.

#### Redirections {#redirects}

Les redirections sont suivies jusqu'à 10 sauts. Un saut vers une autre origine (autre
hôte ou port, ou une régression `https` → `http`) ne transporte aucun des `headers`
configurés, ni `Authorization`, `Proxy-Authorization`, `Cookie` ou `Referer` :
les identifiants restent avec l'endpoint que vous avez configuré. Les noms (jamais les
valeurs) des en-têtes retenus sont listés dans la sortie
`redirect_dropped_secret_headers`. Une redirection de même origine les garde.

## Types de contrôles spéciaux {#special-check-types}

### Heartbeat {#heartbeat}

Surveillance passive qui attend des pings entrants à intervalles réguliers. Au lieu de
SolidPing vérifiant un service, c'est le service qui ping SolidPing pour signaler qu'il est
vivant.

:::tip Microcontrôleurs et modems cellulaires
Un appareil sans place pour une pile TLS peut pousser le même heartbeat sur TCP ou UDP brut,
une ligne par battement, éventuellement signé HMAC et portant des volts de batterie ou le RSSI
comme métriques. Voir [Appareils embarqués (TCP/UDP)](./embedded-push.md).
:::

| Option | Description | Défaut |
|--------|-------------|---------|
| Période | Intervalle de ping attendu | `60s` |

Il n'y a pas de réglage de grâce séparé. La règle est :

- le contrôle est **disponible** tant que le dernier battement a au plus **1× la période** ;
- un battement `running` (une tâche qui a dit « j'ai démarré ») a droit à **2× la période**
  avant d'être lu comme une exécution qui ne s'est jamais terminée ;
- un contrôle **nouveau** qui n'a jamais reçu de battement reste **en attente** pendant ses
  premières **2 périodes**, pour que déployer l'expéditeur quelques minutes après la création
  du contrôle ne page personne. Ensuite il est indisponible jusqu'au premier battement.

**Les contrôles heartbeat n'ont pas de régions.** Ils ne font aucune requête sortante, donc
SolidPing les évalue lui-même, une fois par période, indépendamment de toute région
ou agent. Une liste de régions envoyée via l'API, MCP ou un fichier config-as-code est
acceptée et ignorée.

**Cas d'usage :**
- Surveillance de tâches cron
- Vérification d'achèvement de sauvegardes
- Health checks de traitements par lots
- Connectivité d'appareils IoT

Les métadonnées de l'appelant de chaque ping (en-tête User-Agent, IP source et méthode HTTP)
sont enregistrées et montrées sur la page de détail du résultat de ce ping — utile pour
confirmer quel script ou hôte ping réellement le contrôle.

#### Deux sortes de lignes de résultat {#heartbeat-result-rows}

L'historique de résultats d'un contrôle heartbeat entrelace **deux** sortes de ligne, et elles
signifient des choses différentes :

| | **Battement** (ligne signal) | **Évaluation du planificateur** |
|---|---|---|
| Écrite quand | votre appelant ping le contrôle | à chaque période |
| Écrite par | l'endpoint heartbeat | l'évaluateur de SolidPing |
| Région | aucune | aucune |
| Clés de sortie | `message`, plus `userAgent` / `remoteAddr` / `httpMethod` / `data` quand l'appelant les a fournies | `evaluation: true`, `lastSignalAt`, `lastSignalResultUid`, plus `overdueBy` ou `runStarted` quand ils s'appliquent |

**`evaluation: true` est la façon fiable de les distinguer.** Un battement ingéré ne le porte
jamais, donc son absence signifie que la ligne est un vrai signal. Dans le
tableau de bord, les lignes d'évaluation portent un badge « Evaluation » atténué dans la table
Recent Results et une carte « Scheduler evaluation » — avec un lien vers le battement qu'elle
a examiné — sur la page de détail du résultat.

Donc un ping est habituellement suivi, à la prochaine coche du contrôle, d'une seconde ligne :
l'évaluation confirmant qu'il est arrivé à temps. Que cette ligne n'ait pas de métadonnées
d'appelant est attendu, puisque rien n'est entré à ce moment. Dans le tableau de bord, elle
indique « Evaluated by SolidPing every period ».

Messages d'évaluation :

| Situation | Message |
|---|---|
| Le dernier battement était `up` et est arrivé dans la période | `Heartbeat on time` |
| Le dernier battement était `up` mais est maintenant plus vieux que la période | `Heartbeat overdue` |
| Le dernier battement rapportait un échec (`?status=down`) | `Last heartbeat reported failure` |
| Le dernier battement rapportait une erreur (`?status=error`) | `Last heartbeat reported error` |
| Un battement `running` est encore dans la fenêtre de grâce de 2× la période | `Run in progress` |
| Un battement `running` a dépassé cette fenêtre | `Run started but never completed` |
| Aucun battement enregistré du tout | `No heartbeat received` |

:::note Rétention brute
L'évaluation lit le battement stocké le plus récent. Les résultats bruts sont gardés pendant
une fenêtre limitée (24 h par défaut) avant d'être agrégés, pour qu'un contrôle silencieux
depuis plus longtemps que cela n'ait plus de battement à pointer et que ses évaluations
lisent
`No heartbeat received` — le même message que reçoit un contrôle jamais pingé.
:::

Les clés ci-dessus font partie de la surface d'API documentée : tout ce qui lit
`output` depuis `GET /api/v1/orgs/{org}/results` ou via le serveur MCP
(`list_results`, `diagnose_check`) les voit, et devrait brancher sur
`evaluation` plutôt que sur le texte du message.

**Envoi du jeton.** Le tableau de bord génère une URL `?token=` qui fonctionne partout, mais
le jeton peut aussi voyager comme en-tête `Authorization: Bearer` — utile quand vous préférez
ne pas mettre un secret dans une URL (journaux d'accès de proxy et CDN, historique shell,
en-têtes `Referer`). Les deux formes sont acceptées pour toujours ; si une requête fournit les
deux, l'en-tête gagne.

```bash
# Query string (works everywhere, including a bare browser tab)
curl "https://your-solidping.example.com/api/v1/heartbeat/default/my-cron-job?token=<TOKEN>"

# Authorization header (keeps the token out of logs and URLs)
curl -H "Authorization: Bearer <TOKEN>" \
  "https://your-solidping.example.com/api/v1/heartbeat/default/my-cron-job"
```

**Corps structuré.** La clé `message` d'un corps JSON devient toujours le message du ping
exactement comme avant. Une clé `durationMs` — un nombre de millisecondes,
entre 0 et 604 800 000 (7 jours) — devient le temps de réponse du résultat,
alimentant le graphique de temps de réponse du contrôle exactement comme la durée mesurée
d'une sonde active ; une valeur invalide (mauvais type, négative, ou au-delà du plafond)
est ignorée à cette fin mais toujours affichée dans la carte « Data » ci-dessous, pour que
vous puissiez voir exactement ce qui a été envoyé. Toute autre clé du corps est stockée
à côté et montrée dans cette carte « Data » de la page de détail du résultat — pratique pour
une URL d'exécution CI, un SHA de commit, un compte d'enregistrements ou un identifiant de lot.
Le corps est plafonné à 8 KiB ; un JSON malformé est toléré (le ping est toujours enregistré
avec un message vide), mais un corps au-delà du plafond est rejeté avec `400`.

```bash
curl -X POST -H "Authorization: Bearer <TOKEN>" \
  -H "Content-Type: application/json" \
  -d '{"message":"backup completed","durationMs":42000,"recordCount":18234,"runUrl":"https://ci.example.com/runs/512"}' \
  "https://your-solidping.example.com/api/v1/heartbeat/default/my-cron-job"
```

#### Surveiller GitHub Actions {#monitoring-github-actions}

Votre workflow nocturne peut cesser de tourner sans que personne ne le remarque. GitHub vous
envoie déjà un e-mail quand un workflow *échoue*, mais il n'a aucun moyen de vous dire qu'un
workflow planifié n'a jamais *tourné* du tout — et GitHub **désactive automatiquement les
workflows planifiés après 60 jours d'inactivité du dépôt**, silencieusement. Une expression
cron cassée, une branche par défaut renommée, ou un secret supprimé peuvent tout aussi bien
arrêter une planification de se déclencher, avec zéro notification dans les deux cas. C'est
exactement le manque qu'un contrôle heartbeat comble : son `period` est une assertion sur
*l'absence* — « si aucun ping n'arrive à temps, ouvrir un incident » — qu'aucun système
de notification-sur-échec ne peut faire.

[`fclairamb/solidping-action`](https://github.com/fclairamb/solidping-action)
enveloppe le ping en une étape, mappant l'issue de la tâche au bon statut heartbeat et
construisant un message exploitable (URL d'exécution, nom du workflow, numéro d'exécution,
SHA de commit, acteur) depuis le contexte `github` :

```yaml
- uses: fclairamb/solidping-action@v1
  if: always()
  with:
    org: acme
    check: nightly-backup
    token: ${{ secrets.SOLIDPING_HEARTBEAT_TOKEN }}
    status: ${{ job.status }}
```

`status` devrait toujours être `${{ job.status }}` ; l'action le mappe au vocabulaire de
SolidPing :

| `job.status` | Statut heartbeat |
|---|---|
| `success` | `up` |
| `failure` | `down` |
| `cancelled` | aucun ping envoyé |
| autre chose | `error` |

C'est pour les workflows **`on: schedule` uniquement** — pas le CI déclenché par push. Le
`period` d'un heartbeat n'a de sens que pour une tâche cron censée tourner toutes les N
minutes ; une tâche déclenchée par push n'a pas de période, donc un dépôt calme sans push
pendant quelques jours déclencherait la fenêtre de grâce et pagerait quelqu'un pour rien.
Signaler les échecs d'un CI déclenché par push est une autre fonctionnalité utile, mais ce
n'est pas celle-ci.

### Vivacité de localisation privée {#private-location-liveness}

Surveille les agents de l'une de vos [localisations privées](./private-locations.md).
SolidPing en crée un pour chaque localisation privée, nommé
`Private location: <name>` avec le slug `private-location-<slug>`. Vous ne le créez pas
vous-même.

| Situation | Statut | Sortie |
|---|---|---|
| chaque agent actif vu dans les 5 dernières minutes | Disponible | `2 agents connected` |
| certains agents vus, d'autres non | Avertissement | `1 of 2 agents offline: office-2 last seen 13:41 UTC` |
| aucun agent vu dans les 5 dernières minutes | Indisponible | `No agent connected since 13:41 UTC` |
| aucun agent enrôlé encore | En attente | rien n'est écrit, pas d'incident |

« Vu » est le dernier contact de l'agent avec SolidPing (connexion, le keepalive de 25 s,
une prise de tâche ou un résultat). La fenêtre de 5 minutes absorbe les blips de reconnexion.
Quand le dernier agent de la localisation s'est déconnecté, le résultat Indisponible nomme
aussi pourquoi : timeout de ping, révoqué, arrêt du serveur ou erreur.

C'est un contrôle normal à tout autre égard : périodes de confirmation et de récupération,
politique d'escalade, intégrations (les défauts de l'organisation sont attachés à la
création), fenêtres de maintenance pour les mises à niveau planifiées des agents, pages de
statut, SLOs et historique.

- **Pas de régions.** SolidPing l'évalue lui-même, à chaque période (défaut 1
  minute), jamais dans la localisation qu'il surveille.
- **Gratuit.** Il ne compte ni dans votre quota de contrôles ni dans votre limite de
  contrôles par minute.
- **Modifiable :** période, politique d'escalade, intégrations, périodes de confirmation et
  de récupération. La localisation qu'il surveille ne peut pas être changée, et il ne peut
  pointer que vers une de vos propres localisations privées.
- **Renoncer :** désactivez-le, ou supprimez-le. Le supprimer est mémorisé : SolidPing
  ne le recréera pas, et la page Localisations privées affiche « Liveness monitor
  off » avec un bouton pour le réactiver. Supprimer la localisation supprime son
  moniteur.

### JavaScript {#javascript}

Scripts de surveillance personnalisés avec logique arbitraire, exécutés sur un vrai moteur JS
bac à sable à chaque exécution : se connecter via un formulaire et tenir une session, chaîner
une connexion par jeton bearer dans un appel authentifié, ou agréger plusieurs
contrôles en un seul résultat.

Période minimale : `30s` (défaut `1m`) — voir [Intervalles de contrôle](#check-intervals).

**Cas d'usage :**
- Workflows API complexes en plusieurs étapes
- Validation de logique métier personnalisée
- Contrôles conditionnels basés sur l'heure ou l'état
- Agréger plusieurs contrôles en un seul
- **Vérification de flux de connexion** — un contrôle `js` peut piloter une vraie page
  Chrome headless (remplir le formulaire, cliquer, asserter sur ce qui est rendu) via son API
  `browser` ; un script qui en ouvre une tourne au plancher `1m` du contrôle navigateur

**Où placer un identifiant, comment fonctionnent `http` et `http.session()`, l'API complète
`solidping.*`/`base64`/`browser`/`console`, et des exemples complets et testés (chaînage
bearer-token, connexion par pot de cookies, connexion à un formulaire dans un vrai navigateur,
Basic auth, workflows de nettoyage, agrégation de sous-contrôles) sont sur leur propre page :**
[**Contrôles JavaScript →**](./javascript-checks.md)

### Navigateur {#browser}

Surveillance basée sur un navigateur headless utilisant un vrai moteur de navigateur.

Période minimale : `60s` (défaut `5m`) — une exécution de navigateur headless coûte plusieurs
secondes, donc des périodes plus rapides occuperaient un créneau de surveillance en continu.
Voir [Intervalles de contrôle](#check-intervals).

**Cas d'usage :**
- Surveillance d'application monopage
- Détection de régression visuelle
- Vérifications de contenu rendu en JavaScript

Un contrôle navigateur **charge une page** : naviguer, éventuellement attendre un sélecteur,
éventuellement chercher un mot-clé. Il n'a ni clic ni frappe. Pour *piloter* la page
— remplir un formulaire, cliquer, asserter sur le résultat — écrivez un
[contrôle `js` et utilisez son API `browser`](./javascript-checks.md#browser).

#### D'où vient Chrome {#where-chrome-comes-from}

L'image SolidPing est distroless et n'embarque délibérément **aucun navigateur** — un contrôle
navigateur pilote un Chrome qui vit en dehors du processus SolidPing. Il y a deux façons de
lui en donner un, et rien n'est jamais téléchargé à l'exécution.

**1. Chrome distant via CDP (recommandé, et la seule option en conteneurs).**
Pointez le worker vers un Chrome headless de longue vie parlant le Chrome DevTools
Protocol :

| Réglage | Variable d'environnement | Signification |
|---|---|---|
| `checkers.browser.cdp_url` | `SP_CHECKERS_BROWSER_CDP_URL` | Adresse Websocket/HTTP de l'endpoint CDP, p. ex. `ws://browser:9222` |
| `checkers.browser.chrome_path` | `SP_CHECKERS_BROWSER_CHROME_PATH` | Binaire Chrome local pour le repli ci-dessous |
| `checkers.browser.no_sandbox` | `SP_CHECKERS_BROWSER_NO_SANDBOX` | Démarrer le Chrome local avec `--no-sandbox` (défaut `false`). Voir le repli ci-dessous |

Chaque exécution ouvre un **contexte de navigateur isolé (incognito) et un onglet**
neufs, démantelés ensuite, pour que des contrôles consécutifs ne partagent jamais cookies,
stockage ni service worker. Comme le processus du navigateur tourne déjà, la durée mesurée
n'inclut plus le démarrage à froid ~1 s de Chrome.

La forme de déploiement attendue est un **sidecar à côté de chaque worker de contrôles** —
`chromedp/headless-shell`, épinglé à un tag pour que chaque région tourne la même version de
Chrome, joint sur localhost. En Docker Compose, c'est un service supplémentaire ; voir
[Installation Docker Compose](../installation/docker-compose.md#browser-checks-headless-chrome).
En Kubernetes, c'est un second conteneur dans le Pod du worker avec
`SP_CHECKERS_BROWSER_CDP_URL=ws://127.0.0.1:9222`.

Si l'endpoint est injoignable, le contrôle rapporte une **erreur** — jamais « indisponible ».
Votre site surveillé n'est pas mis en cause parce que votre sidecar navigateur est
indisponible, et SolidPing n'ouvrira pas de faux incident pour cela. La capacité `browser`
(ci-dessous) tombe aussi au prochain heartbeat du worker.

Le même sidecar sert maintenant aussi les contrôles `js` : l'[API `browser`](./javascript-checks.md#browser)
d'un script ouvre sa page via cet endpoint, sous le même plafond de créneaux et le même
contexte isolé. Donnez-en un à chaque région qui exécute des contrôles `js`, ou épinglez les
scripts utilisant le navigateur aux régions dont la liste de capacités montre `browser` — un
contrôle `js` est planifié comme contrôle `js` et n'est pas routé vers une région capable de
navigateur pour vous.

**3. L'image `-chrome`.** `ghcr.io/fclairamb/solidping:latest-chrome` est l'image de version
avec un Chrome headless dedans et
`SP_CHECKERS_BROWSER_CHROME_PATH` déjà défini : un `docker run` suffit, voir
[Installation Docker](../installation/docker.md#browser-checks).

**2. Binaire Chrome local (repli).** Sans `cdp_url` configuré, SolidPing exécute un
Chrome/Chromium installé localement : `chrome_path` si défini, sinon
les noms de binaires habituels (`google-chrome`, `chromium`, `chromium-browser`, …).
C'est le chemin sans configuration sur un portable de développeur et une option pour les
agents installés sur un hôte qui a déjà Chrome. SolidPing ne télécharge jamais un navigateur.

Ce Chrome garde son **bac à sable** : un contrôle navigateur charge des pages que SolidPing ne
contrôle pas, et le bac à sable est ce qui empêche une exploitation de renderer de tourner
comme l'utilisateur SolidPing (ou agent). Si Chrome ne peut pas se mettre en bac à sable sur
l'hôte, le contrôle échoue avec une erreur nommant les correctifs : utilisez l'image
`-chrome` ou un conteneur CDP séparé, ou, seulement si chaque auteur de contrôle et chaque
site vérifié sont de confiance, définissez `SP_CHECKERS_BROWSER_NO_SANDBOX=true`.

#### Concurrence {#concurrency}

Au plus **4 exécutions de navigateur à la fois par worker** — une exécution de navigateur coûte
des ordres de grandeur de plus qu'une sonde réseau, et un pool d'onglets non borné affamerait
le sidecar. Une cinquième exécution attend un créneau dans son propre budget de timeout et
rapporte un timeout si aucun ne se libère. Un script `js` tenant une page compte comme l'une
des quatre, tant qu'il la tient. Espacez les contrôles navigateur,
ou ajoutez des workers, plutôt que d'abaisser leur période.

#### Captures d'écran {#browser-screenshots}

Activez **Capture d'écran en cas d'échec** (`screenshot: true`) et une exécution se terminant
`down` ou `timeout` capture une image WebP de la page. La capture est prise un moment après que
le contrôle a décidé que la page était en mauvaise santé, depuis la région qui l'a exécuté,
donc traitez-la comme une preuve plutôt que comme l'image exacte de l'échec.

Chaque contrôle navigateur charge la page dans une fenêtre de bureau **1280x800**, et la
capture ne montre que ce premier écran, pas la page entière. Un échec plus bas (un mot-clé
manquant dans le pied de page, une cible `waitSelector` sous le pli) n'est pas visible dans
l'image ; la sortie d'erreur du contrôle le nomme toujours.

La page du contrôle a une carte **Screenshots** (contrôles navigateur et `js` seulement).
Elle montre la dernière capture, quand et depuis quelle région elle a été prise, et un lien
vers son incident quand elle en a un. Les captures plus anciennes s'alignent dans une bande
en dessous. Cliquez sur une image pour l'ouvrir en taille réelle. La carte liste :

- la capture d'écran de chaque incident que le contrôle a ouvert ou rouvert ;
- les captures des exécutions en échec qui n'ont ouvert aucun incident : une exécution dans la
  période de confirmation, un blip qui s'est rétabli avant qu'elle ne s'écoule, un échec dans
  une seule région, ou une exécution d'une panne dont l'incident a déjà sa capture d'apparition.
  Un contrôle garde les **5** dernières de celles-ci ; la sixième remplace la plus ancienne.
  Supprimer le contrôle les supprime.

**Capturer maintenant.** Le bouton de la carte exécute le contrôle une fois, immédiatement,
depuis l'une de ses régions (sur une localisation privée, l'agent de la localisation
l'exécute), avec la capture forcée quel que soit le résultat, même quand la page est saine et
même quand **Capture d'écran en cas d'échec** est désactivé. L'exécution est enregistrée comme
n'importe quelle autre. La capture apparaît sur la carte quelques secondes plus tard et compte
dans les mêmes 5. Elle est limitée à une capture par contrôle par minute et 20 par
organisation par heure. Une localisation privée tournant avec un agent plus ancien que cette
fonctionnalité exécute le contrôle mais ne force pas la capture. Si l'exécution se termine
sans capture d'écran (la capture a échoué ou a expiré, le navigateur était injoignable, ou un
script `js` n'a jamais appelé `page.screenshot()`), la carte cesse d'attendre et montre
pourquoi.

Les captures d'écran sont visibles par chaque membre de l'organisation qui peut voir le
contrôle, et jamais sur une page de statut, un badge ou une notification d'abonné.

#### Capacité régionale {#region-capability}

Les workers s'auto-rapportent une capacité `browser` (un endpoint CDP joignable, ou un binaire
local), agrégée par région aux côtés d'`ipv4`/`ipv6`. Créer ou modifier un contrôle navigateur
dans une région dont les workers actifs ne rapportent aucun navigateur produit un
**avertissement** nommant une région qui en a un — le contrôle est quand même enregistré et
tourne quand même. Une région sans worker actif, ou servie par un agent antérieur à la sonde,
rapporte `unknown` et n'avertit jamais.

## Options communes {#common-options}

Tous les types de contrôles prennent en charge ces options communes :

| Option | Description | Défaut |
|--------|-------------|---------|
| `name` | Nom d'affichage | - |
| `description` | Description | - |
| `enabled` | Activer/désactiver le contrôle | `true` |
| `period` | Intervalle du contrôle | `60s` pour la plupart des types (par exemple `5m` pour DNS, `6h` pour SSL) |
| `timeout` | Délai d'expiration de la requête | Dépend du type |
| `regions` | Régions de workers d'où exécuter | Placement automatique sur 2 régions, voir [Placement régional](./region-placement.md) |
| `confirmationPeriodSeconds` | Secondes d'échecs avant l'ouverture d'un incident (`0` = au premier échec) | `120` |
| `recoveryPeriodSeconds` | Secondes de résultats réussis avant la résolution de l'incident (`0` = au premier succès) | `120` |
| `reminderIntervalSeconds` | Re-notifier les canaux toutes ces secondes tant qu'un incident est ouvert et non accusé : `0` désactivé, ou `900` à `86400`. Voir [Rappels](./incidents.md#reminders) | `null` (défaut de l'organisation, lui-même désactivé) |
| `ipVersion` | Famille d'adresses à sonder (`auto`, `ipv4`, `ipv6`) | `auto` |
| `inverted` | Signaler un contrôle qui réussit comme indisponible et un contrôle qui échoue comme disponible — voir [Résultat inversé](#inverted-result) | `false` |

Escalade, contrôles avec plusieurs régions (`failQuorum`) et backoff de flapping : voir
[Incidents](./incidents.md#thresholds).

### Version d'IP {#ip-version}

**Un contrôle IPv4 ne vérifie pas la joignabilité IPv6.** Par défaut, un contrôle résout
sa cible et sonde exactement une adresse — la famille sur laquelle il tombe d'abord.
Donc un hôte double pile dont le chemin IPv6 est cassé (un enregistrement AAAA manquant, une
règle de pare-feu jamais ajoutée pour v6, une route v6 morte, un répartiteur de charge à
l'écoute seulement sur v4) continue de rapporter **disponible** pendant que tout utilisateur
IPv6 est indisponible.

Définissez `ipVersion` pour épingler le contrôle à une famille, ou choisissez-la sous
**Advanced → IP version** dans le tableau de bord :

| Valeur | Signification |
|--------|---------|
| `auto` (défaut) | Aucune contrainte — sonde une adresse, exactement comme avant que cette option existe. Comportement inchangé pour tout contrôle qui ne la définit pas. |
| `ipv4` | Sonde en IPv4 seulement. Échoue si la cible ne publie aucun enregistrement A. |
| `ipv6` | Sonde en IPv6 seulement. Échoue si la cible ne publie aucun enregistrement AAAA. |

La famille qu'une sonde a réellement utilisée est rapportée comme champ `ip_version` de
la sortie du résultat, et montrée sur la page de détail du contrôle — donc un contrôle
`ipVersion: ipv6` qui rapporte `ip_version: ipv6` est une vraie couverture IPv6, vérifiée.

**Avertissement de repli.** Avec `auto`, une cible double pile dont la famille préférée a
échoué (erreur de numérotation) ou est restée silencieuse plus d'une seconde tandis que
l'autre famille a répondu est rapportée comme un **avertissement** (affiché *dégradé* une fois
agrégé ; il compte toujours comme disponible) au lieu de disponible. La sortie du résultat
porte
`ip_fallback: {"failed": "ipv6", "reason": "timeout", "after_ms": 1200}` et le
message `IPv6 unreachable from this region, answered over IPv4`. Une sonde indisponible pour
une autre raison garde son statut (le champ est toujours enregistré), et un contrôle épinglé à
une famille n'obtient jamais cet avertissement. Cela s'applique au contrôle HTTP et au contrôle
Prometheus.

**Un contrôle couvre une famille.** `auto` signifie « en choisir une », pas « sonder les
deux » — c'est une différence délibérée avec Better Stack, où une valeur non définie surveille
les deux. Pour couvrir les deux familles, créez deux contrôles sur la même cible, un épinglé à
chacune ; l'[importateur Better Stack](./migrate/from-better-stack.md) avertit quand un
moniteur s'est appuyé sur ce
défaut.

Pris en charge sur `http`, `tcp`, `udp`, `icmp`, `ssl`, `ssh`, `smtp`, `imap`, `pop3`
et `dnsbl` (où seuls `auto`/`ipv4` sont acceptés — les listes de blocage DNS sont indexées
par adresse IPv4). Le tableau de bord n'affiche l'option que sur les types qui la prennent en
charge, piloté par `supportsIpVersion` sur `/api/v1/orgs/{org}/check-types`.

**Les contrôles `dns` ne prennent pas `ipVersion`** et le rejettent. Pour un contrôle DNS,
l'option pourrait signifier soit « quels types d'enregistrements asserter » soit « quel
transport pour joindre le serveur de noms » — deux fonctionnalités différentes. Utilisez le
`record_type` (`A` / `AAAA`) propre au contrôle `dns` pour asserter sur des enregistrements.

**Les contrôles tunnéliqués ne prennent pas non plus `ipVersion`** et rejettent la paire. Un
[contrôle tunnéliqué](./tunnels.md) est résolu et numéroté de l'autre côté du
bastion, donc la famille d'adresses est le choix du tunnel — l'épingler ici ne pourrait être
qu'une déclaration que le worker ne peut pas honorer.

**Quand un worker n'a pas d'IPv6.** Un contrôle épinglé à une famille que le worker lui-même
ne peut pas émettre échoue avec une erreur explicite le disant — elle nomme la sortie manquante
du worker plutôt que d'accuser la cible. Si vous la voyez, changez la région du contrôle plutôt
que d'enquêter sur votre service.

### Sockets Unix {#unix-sockets}

Un service qui n'écoute que sur un socket Unix (une app web sur `/run/app/app.sock`,
Redis sur `/run/redis/redis.sock`, Postgres dans `/var/run/postgresql/`) peut être
surveillé par le contrôle habituel de son protocole, avec un chemin de socket à la place de
l'hôte et du port.

| Contrôle | Champ | Forme d'URL |
|-------|-------|----------|
| [TCP](#tcp) | `socket` | `unix:///run/app/app.sock` |
| [HTTP](#http) | `unix_socket` | `http+unix:///run/app/app.sock:/health` |
| [Redis](#redis) | `socket` | `redis+unix:///run/redis/redis.sock?db=0` |
| [PostgreSQL](#postgresql) | `socket` (le fichier socket, p. ex. `/var/run/postgresql/.s.PGSQL.5432`, pas le dossier) | `postgres+unix:///var/run/postgresql/.s.PGSQL.5432?dbname=app&user=monitor` |
| [MySQL](#mysql) | `socket` (p. ex. `/run/mysqld/mysqld.sock`) | `mysql+unix:///run/mysqld/mysqld.sock?user=monitor&db=app` |
| [MongoDB](#mongodb) | `socket` (p. ex. `/tmp/mongodb-27017.sock`) | `mongodb+unix:///tmp/mongodb-27017.sock?db=admin` |
| [SMTP](#smtp) | `socket` (socket de soumission d'un MTA local ; ni STARTTLS ni TLS implicite) | `smtp+unix:///run/postfix/submission.sock` |

La fonctionnalité est **désactivée par défaut**. Un opérateur l'active en listant les
sockets que les contrôles peuvent atteindre dans `checkers.unix_socket_paths`
(`SP_CHECKERS_UNIX_SOCKET_PATHS`, séparées par virgules) : chemins de sockets exacts, ou
préfixes de dossiers terminés par `/`. Un chemin hors de la liste est refusé quand le
contrôle est enregistré et de nouveau quand il tourne. Les chemins doivent être absolus et
propres (pas de `..`) ; les sockets abstraits (`@name`) ne sont pas pris en charge.

- **Les régions partagées sur SaaS refusent les sockets.** Un contrôle socket doit être épinglé
  à l'une de vos [localisations privées](./private-locations.md). L'agent applique alors *ses*
  `SP_CHECKERS_UNIX_SOCKET_PATHS` propres, pas celles du serveur.
- **La garde de sortie refuse les sockets** : un worker qui bloque les cibles privées n'en ouvre
  jamais un, et non plus un contrôle tunnéliqué SSH.
- **Permissions** : le processus SolidPing a besoin des permissions de lecture et écriture sur
  le fichier socket. Un fichier manquant rapporte `ENOENT`, un service mort `ECONNREFUSED`,
  un problème de permission `EACCES`.
- **Un hôte n'est jamais un chemin.** Le `host` PostgreSQL doit être un nom d'hôte ou une
  adresse IP : un dossier (`/var/run/postgresql`) ou un `@name` est refusé, et un socket local
  passe par `socket` plus la liste blanche. Aucun contrôle n'ouvre un socket depuis son champ
  hôte, même pour une ligne enregistrée avant cette règle.
- **Conteneurs** : un SolidPing tournant dans un conteneur ne voit que les sockets montés dans
  lui. Montez le **dossier** du socket (`-v /run/app:/run/app`),
  pas le fichier socket (`-v /run/app/app.sock:/run/app/app.sock`) : un service qui redémarre
  supprime son socket et en crée un nouveau, et un montage lié à un seul fichier continue de
  pointer vers l'ancien, mort. Le contrôle rapporte alors `ECONNREFUSED` jusqu'au
  redémarrage du conteneur, alors même que le service est de retour. SolidPing lui-même ouvre
  une connexion neuve à chaque exécution.
- Le tableau de bord n'offre la cible socket qu'une fois la liste blanche définie, ou sur un
  contrôle épinglé aux localisations privées seulement.

:::danger
N'autorisez jamais dans la liste blanche `/var/run/docker.sock`, un dossier le contenant, ni
`/run/`. Une requête sur le socket Docker, c'est root sur l'hôte, et la liste blanche
s'applique à chaque membre qui peut créer un contrôle.
:::

### Tunnel {#ssh-tunnel}

Chaque type de contrôle **basé sur TCP** peut joindre sa cible via un
[contrôle tunnel](./tunnels.md) — définissez `tunnelCheckUid` à une référence vers un contrôle
`ssh` ayant `expected_fingerprint` défini ou vers un contrôle `socks5`, ou choisissez-le sous
**Advanced → Run through a tunnel** dans le tableau de bord. Un contrôle tunnel peut
lui-même être tunnéliqué, jusqu'à 4 sauts ([tunnels chaînés](./tunnels.md#chained-tunnels)).
Cela couvre les cas d'usage classiques de bastion (une base de données ou un broker sur un
réseau privé) : `http`, `tcp`, `ssl`, `websocket`, `grpc`, `postgresql`, `mysql`,
`mssql`, `oracle`, `clickhouse`, `redis`, `mongodb`, `rabbitmq`, `kafka`, `mqtt`,
`smtp`, `imap`, `pop3`, `ftp`, et les contrôles tunnel eux-mêmes, `ssh` et
`socks5`.
Un [contrôle `js`](./javascript-checks.md#running-through-an-ssh-tunnel) peut aussi être
tunnéliqué : ses handles `http.*` et socket sont numérotés via le tunnel, mais un
sous-contrôle d'un type non listé ou `browser.open()` est refusé plutôt que d'être exécuté
depuis le réseau propre du worker.

Les types basés sur UDP et ICMP (`icmp`, `udp`, `ntp`, `snmp`, `dns`, `dnsbl`, `sip`,
`a2s`) ne peuvent pas être tunnéliqués — une redirection SSH `direct-tcpip` et un `CONNECT`
SOCKS5 sont TCP seulement. Le tableau de bord n'affiche l'option que sur les types qui la
prennent en charge, piloté par `supportsTunnel` sur `/api/v1/orgs/{org}/check-types`.

### Résultat inversé {#inverted-result}

*Depuis v0.75.*

Certains contrôles décrivent l'état qui ne devrait **pas** se produire : un port qui doit
rester fermé, un hôte qui doit rester injoignable, un processus qui ne doit pas tourner.
Définissez `inverted` sur un tel contrôle et le sens du résultat s'inverse :
**condition remplie = indisponible**. Un contrôle qui réussit est signalé comme indisponible,
un contrôle qui échoue comme disponible, et les notifications et incidents suivent ce verdict
inversé.

| Statut brut | Statut stocké | Pourquoi |
|---|---|---|
| `up` | `down` | La condition (ce qui devrait être anormal) était remplie. |
| `down` | `up` | Condition non remplie — sain. |
| `timeout` | `up` | Une cible derrière un pare-feu ou injoignable dépasse généralement le délai, donc un délai dépassé signifie que la condition n'est pas remplie. |
| `warning` | `down` | Un avertissement compte comme disponible aujourd'hui, donc il s'inverse avec lui. |
| `error` | `error` | Une sonde cassée ne doit jamais paraître saine. |

Les statuts de cycle de vie (`created`, `running`, `degraded`) restent inchangés.

Un contrôle inversé qui signale indisponible échoue avec la phrase **"Expected the check to
fail, but it succeeded"** ; le détail original de la sonde reste disponible sur le résultat
(`original_error` / `original_message`, et `original_status` porte le verdict brut). Le tableau
de bord marque les contrôles inversés d'un badge **Inverted** sur la liste des contrôles, la
vue scindée et la page de détail.

Cela fonctionne sur tous les types de contrôles, y compris les passifs. Pour un contrôle
de type heartbeat ou réception d'e-mail, le signal reçu est la condition : un heartbeat
inversé alerte quand un battement arrive, et un battement manquant compte comme sain.

L'option est disponible sur le formulaire de création dans une section dédiée **Invert result**
(accessible par lien profond avec `?section=inverted`), sous la forme `inverted` dans
l'[API](/api) et dans le [config as code](./config-as-code.md), ainsi qu'à l'import depuis
Uptime Kuma comme le mode *upside-down* du monitor. L'activer sur un contrôle existant
s'applique à partir du résultat suivant — l'historique et les incidents ne sont pas réécrits.
La réponse de [`POST checks/test-run`](/api) montre toujours le verdict brut, non inversé,
quel que soit le réglage.

## Intervalles de contrôle {#check-intervals}

Formats d'intervalle pris en charge :

- Secondes : `10s`, `30s`, `60s`
- Minutes : `1m`, `5m`, `15m`
- Heures : `1h`, `6h`, `24h`, `168h` (1 semaine), `336h` (2 semaines), `720h` (30 jours)

Le sélecteur d'intervalle du tableau de bord offre 1 semaine / 2 semaines / 30 jours pour tout
type de contrôle dont le `MaxPeriod` le permet (non plafonné par défaut — voir la table
ci-dessous), utile pour les contrôles à évolution lente comme l'expiration de domaine. Chaque
région que vous sélectionnez exécute toujours le contrôle à l'intervalle complet — voir
[Plusieurs régions](#multiple-regions).

### Intervalles minimaux {#minimum-intervals}

L'API impose une période minimale par type de contrôle — à la fois dans le tableau de bord et
sur les appels API directs (`400 VALIDATION_ERROR` nommant le plancher) :

| Type de contrôle | Période minimale | Période par défaut |
|------------|----------------|----------------|
| `browser` | `60s` | `5m` |
| `js` | `30s` | `1m` |
| `ssl` | `1h` | `6h` |
| `domain` | `6h` | `24h` |
| `dnsbl` | `15m` | `1h` |
| `crawl` | `1h` | `24h` |
| Tous les autres types | `10s` | `1m` |

Les types de contrôles lourds (navigateur headless, scripts personnalisés) portent des
planchers plus élevés parce que chaque exécution peut occuper un créneau de surveillance
plusieurs secondes — une période rapide tiendrait un exécutant occupé à plein temps. Les
contrôles existants sont préservés : une période créée avant qu'un plancher ne soit relevé
continue de fonctionner, et la limite s'applique à la prochaine modification. La page de détail
du contrôle montre un avertissement quand un contrôle occupe 50 % ou plus d'un créneau
d'exécutant (son *cycle d'utilisation*).

Minimum recommandé : `30s` pour la production.

### Plusieurs régions {#multiple-regions}

La `period` s'applique **par région** : chaque région que vous sélectionnez exécute le contrôle
à l'intervalle complet, et SolidPing décale les régions sur la période pour qu'elles ne se
déclenchent pas toutes en même temps. Un contrôle `60s` sur 3 régions tourne toutes les 60
secondes *dans chaque région* (à environ 20 secondes d'intervalle), pour un intervalle de
détection combiné d'environ 20 secondes — sélectionner plus de régions multiplie la couverture,
il ne divise pas la fréquence.

Par défaut, le décalage inter-régions (« spread ») est `period ÷ nombre de régions`. Définissez
`regionSpread` (une durée, d'abord via l'API) pour le remplacer — p. ex. `1s` pour échantillonner
toutes les régions presque simultanément pour une latence comparative inter-régions, ou `0s`
pour les déclencher ensemble. Il doit satisfaire `0 ≤ regionSpread < period`.

Comme chaque région s'exécute indépendamment, un contrôle multi-régions consomme
`régions × 60s ÷ période` contrôles par minute dans la limite de **contrôles par minute** de
votre forfait (un contrôle `60s` sur 3 régions compte 3/min). La page
**Usage** reflète ce multiplicateur.

## Bonnes pratiques {#best-practices}

1. **Utilisez des timeouts appropriés** - Définissez les timeouts selon les temps de réponse
   attendus
2. **Évitez les fréquences excessives** - Les contrôles de moins d'une minute augmentent la
   charge à la fois sur SolidPing et sur les cibles
3. **Utilisez des noms significatifs** - Rendez les noms de contrôles descriptifs pour une
   identification rapide
4. **Définissez des seuils appropriés** - Équilibrez entre le bruit et les vrais problèmes
   manqués
5. **Surveillez depuis plusieurs régions** - Utilisez des workers distribués pour des services
   globaux
6. **Utilisez les contrôles de base de données pour la vraie connectivité** - Préférez les
   contrôles de base de données natifs (PostgreSQL, MySQL, Redis) aux contrôles TCP génériques
   pour la surveillance des bases de données
7. **Tirez parti des contrôles heartbeat** - Utilisez le mode heartbeat pour surveiller les
   tâches cron et les traitements par lots
