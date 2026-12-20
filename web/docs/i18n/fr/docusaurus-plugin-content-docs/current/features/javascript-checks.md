---
sidebar_position: 24
title: Contrôles JavaScript
---

# Contrôles JavaScript

Un contrôle `js` exécute un script que vous écrivez, une fois par exécution, contre un véritable
moteur JavaScript en bac à sable ([goja](https://github.com/dop251/goja)). Il existe pour tout ce
que les types de contrôles fixes ne peuvent pas exprimer : se connecter via un vrai formulaire et
confirmer l'obtention d'une session, chaîner une connexion par bearer token vers un appel
authentifié, agréger plusieurs autres contrôles en un seul résultat, ou sauter une sonde en dehors
des heures ouvrées.

Plutôt décrire le contrôle que l'écrire ? Voir
[Contrôles rédigés par l'IA](/features/ai-authored-checks) : une IA écrit et teste le script une
fois, puis le script simple s'exécute.

Cette page documente la surface d'API réelle du runtime — chaque global qu'un script peut appeler,
ce qu'il renvoie, et où sont ses limites — avec des exemples complets et testés pour les flux
ci-dessus. Chaque exemple encadré de cette page est extrait et compilé par un test Go
([`docs_examples_test.go`](https://github.com/solidping/solidping/blob/main/server/internal/checkers/checkjs/docs_examples_test.go))
qui fait échouer le build en cas d'erreur de syntaxe, et ceux marqués `test:` dans la source sont
de plus **exécutés** contre un véritable fixture HTTP et vérifiés sur leur résultat — donc un
exemple de cette page n'est jamais une capture d'écran de code qui fonctionnait autrefois.

## Comment un script s'exécute {#how-a-script-runs}

- Le moteur est [goja](https://github.com/dop251/goja), une implémentation ECMAScript en pur Go —
  **ni** un navigateur **ni** Node.js.
- Votre script est enveloppé dans une fonction, donc un `return` au niveau supérieur fonctionne et
  c'est ainsi que vous rapportez le résultat : `(function() { <votre script> })()`.
- L'exécution est **synchrone**. Il n'y a pas de `fetch`, pas de `Promise`/`async`, pas de
  `setTimeout`, pas de `require`, pas de DOM. `sleep(ms)` (ci-dessous) est la seule façon
  d'attendre, et le temps d'attente compte dans le timeout du contrôle.
- Une exécution par région par période — le même calendrier que tout autre type de contrôle.
- Le `timeout` du contrôle (défaut et maximum `30s`) interrompt le script en cours ; un script qui
  n'a pas retourné d'ici là ne rapporte jamais son propre statut — voir
  [Contrat de résultat](#result-contract).

## Configuration {#configuration}

| Clé de config | Type | Défini depuis | Notes |
|---|---|---|---|
| `script` | chaîne, ≤ 64 Ko | Formulaire du tableau de bord, API, `sp`, config-as-code | Éditeur de code |
| `env` | map de chaîne → chaîne, ≤ 50 entrées | Formulaire du tableau de bord, API, `sp`, config-as-code | Public, en clair — voir ci-dessous |
| `secrets` | map de chaîne → chaîne, ≤ 50 entrées | Formulaire du tableau de bord, API, `sp`, config-as-code | Chiffré, en écriture seule dans le formulaire — voir ci-dessous |
| `timeout` | chaîne de durée, ≤ `30s` | API, `sp`, config-as-code | Vaut `30s` par défaut. Le seul champ **sans** contrôle dans le tableau de bord |
| `tunnelCheckUid` | uid d'un contrôle `ssh` | Formulaire du tableau de bord (Advanced), API, `sp`, config-as-code | Fait passer les `http.*`, `http.session()` et handles `tcp`/`udp`/`websocket` du script par ce bastion — voir ci-dessous |

**Le formulaire du tableau de bord édite `script`, `env` et `secrets`.** Seul `timeout` n'a pas de
champ dans le formulaire du contrôle `js` — il se définit via l'API REST, la CLI `sp` ou un
document [config-as-code](./config-as-code.md). Une valeur de `timeout` existante est préservée
intacte lorsque vous sauvegardez le formulaire pour autre chose (le même mécanisme `ownedKeys`
qu'utilise chaque formulaire de type de contrôle), donc scripter le timeout d'un contrôle via l'API
puis ajuster son nom dans le tableau de bord ne le réinitialise pas silencieusement.

L'éditeur `secrets` est **en écriture seule** : comme tout autre champ d'identifiant du tableau de
bord, une fois une valeur sauvegardée elle n'est plus jamais affichée — la section affiche à la
place « •••• (encrypted — enter new values to replace) » à l'emplacement de la valeur stockée.
Laisser la section intacte préserve l'identifiant stocké ; éditer ou retirer une ligne est ce qui
le change (ajouter une nouvelle ligne encore vide ne change rien — cela permet d'ajouter un second
identifiant sans retaper le premier). `env` n'a pas cette restriction — il est en clair, donc le
formulaire l'affiche et l'édite comme tout autre champ.

### Paramètres du script : `env` et `secrets` {#script-parameters-env-and-secrets}

Un script lit ses paramètres dans deux maps, et la différence entre elles est l'endroit où la
valeur est stockée :

| Clé de config | Stockage | Global du moteur | Pour |
|---|---|---|---|
| `env` | `config` public, en clair | `env.BASE_URL` | paramètres non secrets — une URL de base, un nom d'utilisateur, un seuil |
| `secrets` | chiffré, jamais renvoyé en lecture | `secrets.PASSWORD` | identifiants |

Les valeurs d'`env` reviennent sur `GET` et apparaissent dans un export config-as-code, donc elles
sont comparables et révisables. Les valeurs de `secrets` non : elles sont retirées de chaque
export, jamais renvoyées au tableau de bord, et **préservées lorsqu'une écriture omet la clé** —
c'est ce qui vous permet d'éditer tout le reste du contrôle sans retaper l'identifiant.

Le script et `env` sont la cible du contrôle : les secrets scellés au navigateur sont liés aux
deux, donc changer une URL de base dans `env` exige de retaper les secrets (voir
[Secrets scellés au navigateur](./browser-sealed-secrets.md#binding-to-the-target)).

**Un mot de passe va dans `secrets`, jamais dans `env`.** `env` est une configuration publique :
elle revient à chaque `GET`, est présente dans chaque export, et est aussi visible que le nom du
contrôle. Si un script a besoin d'un identifiant, il appartient à `secrets`.

Les deux maps acceptent des [références secrètes](./config-as-code.md) — `${param:my-key}`
et `${env:MY_VAR}` — donc un manifeste suivi peut porter
`secrets: { PASSWORD: "${param:sso-password}" }` sans rien de sensible dans git.

```json
{
  "env": { "BASE_URL": "https://acme.com", "USERNAME": "probe" },
  "secrets": { "PASSWORD": "${param:sso-password}" }
}
```

### Exécution via un tunnel SSH {#running-through-an-ssh-tunnel}

Un contrôle `js` peut porter un `tunnelCheckUid` [comme tout autre type compatible
tunnel](./tunnels.md). Une fois défini, trois règles s'appliquent :

- `http.*`, `http.session()` et les handles `tcp`/`udp`/`websocket` sont établis via le bastion —
  le nom d'hôte est résolu de l'autre côté, pas par le worker, et une réponse
  `http.<method>()` tunnellée gagne `tunneled: true` (`udp.open()` reste refusé : l'UDP ne peut pas
  être tunnellé).
- Un sous-contrôle d'un type qui ne prend lui-même **pas** en charge le tunneling
  (`solidping.udp(...)`, `solidping.icmp(...)`, `solidping.dns(...)`, …)
  est refusé avec un résultat d'erreur plutôt qu'exécuté silencieusement depuis le
  réseau propre du worker.
- `browser.open()` lève une exception : Chrome a sa propre pile réseau et ne peut pas être routé
  par le tunnel.

## Contrat de résultat {#result-contract}

La valeur de `return` du script est un objet avec jusqu'à trois champs :

| Champ | Type | Signification |
|---|---|---|
| `status` | chaîne | `"up"`, `"down"` ou `"error"` — voir ci-dessous. Toute autre valeur **non reconnue** est traitée comme `"error"`. |
| `metrics` | objet de nombres | Affichés comme les métriques du contrôle, comme pour tout autre type de contrôle |
| `output` | objet | Affiché sur la page de détail du résultat ; fusionné avec la sortie `console.*` sous `output.console` |

**Un script doit retourner `"up"`, `"down"` ou `"error"` — jamais `"timeout"`.**
`timeout` est réservé au runtime : c'est ce que le contrôle rapporte lorsque le moteur coupe le
script après l'écoulement de son propre `timeout`, pas quelque chose qu'un script décide de
retourner. Si un script pouvait retourner `"timeout"` pour, disons, un amont lent qu'il a
seulement mesuré, le statut signifierait deux choses différentes dans l'historique du même
contrôle — « le runtime a abandonné ce script » et « le script a mesuré quelque chose de lent » —
et la seule chose pour laquelle `timeout` est réellement utile (distinguer les deux) serait
perdue. Rapportez un amont lent mais qui répond comme `"down"` et laissez ses `metrics` porter la
latence.

C'est un contrat sur **ce qu'un script devrait faire**, pas (encore) une règle que le moteur
applique : aujourd'hui, un script qui retourne explicitement `{ status: "timeout" }` est toujours
accepté et rapporté comme le statut timeout, comme si le runtime l'avait coupé — le moteur ne
distingue pas actuellement les deux. Traitez cela comme réservé plutôt que de vous y fier ; une
version future pourrait durcir le moteur pour rejeter un `"timeout"` retourné par le script comme
`"error"` à la place.

Un `status` manquant ou non reconnu, un script qui lève une exception, ou un script qui ne
retourne jamais d'objet du tout sont chacun rapportés comme `"error"` — pas `"down"`. Cette
distinction importe pour l'alerting : `"down"` signifie que le script a vérifié quelque chose et
que cela a échoué ; `"error"` signifie que le script lui-même est cassé (un bug, une faute de
frappe, une exception non gérée) et nécessite une correction, pas un incident sur la cible.

```js
// The minimal contract: nothing else is required.
return { status: "up" };
```

```js
// A more complete return.
return {
  status: "down",
  metrics: { latencyMs: 340 },
  output: { reason: "unexpected status 503" },
};
```

## Référence de l'API {#api-reference}

### `console` {#console}

`console.log/warn/error/info(...)` se comportent comme leurs homonymes du navigateur. Chaque appel
est ajouté à un tampon (plafonné à 16 Ko) qui apparaît comme `output.console` dans le résultat —
l'endroit à consulter lorsque le `return` d'un script n'explique pas ce qui s'est passé.

```js
console.log("about to call", env.BASE_URL);
```

### `sleep(ms)` {#sleepms}

Bloque pendant `ms` millisecondes. C'est la seule façon d'attendre dans un script — aucun
`setTimeout` n'existe — et l'attente compte dans le `timeout` du contrôle.

```js
sleep(200); // wait 200ms, e.g. to let an async side effect settle
```

### `step(name, fn[, options])` {#step}

Nomme une partie du script. `step` exécute `fn`, enregistre `{name, status, durationMs, error}` et
renvoie ce que `fn` a renvoyé. Les étapes sont stockées avec le résultat et affichées sur sa page
de détail (et dans le panneau **Test** de l'éditeur) sous forme de liste : `ok`, `failed` ou
`skipped`, avec la durée et l'erreur.

```js
var page = browser.open();
step("Open the login page", function () { page.goto(env.URL); });
step("Click Se connecter", function () { page.click("text=Se connecter"); });
return { status: "up" };
```

- Quand `fn` lève une exception, l'étape est `failed`, l'erreur est relancée, et chaque appel
  `step()` ultérieur est enregistré `skipped` sans s'exécuter. Le message du résultat devient
  `step 2/3 "Click Se connecter" failed: <error>` au lieu de l'erreur brute du script.
- Les étapes ne peuvent pas être imbriquées : appeler `step()` dans une étape lève une exception.
- Quand une page est ouverte, une étape qui échoue en prend une capture (dans une limite de
  temps), conservée comme capture d'écran du résultat. `step(name, fn, { screenshot: true })` en
  prend une aussi en cas de succès, au plus 5 par exécution.
- Un script qui n'appelle jamais `step()` rapporte exactement ce qu'il faisait avant.

### `env` / `secrets` {#env--secrets}

Objets en lecture seule construits depuis les maps de config `env` et `secrets` —
`env.BASE_URL`, `secrets.PASSWORD`. Voir
[Paramètres du script](#script-parameters-env-and-secrets) ci-dessus. Un nom présent
dans `env` est `undefined` sous `secrets` et vice versa — les deux ne fusionnent jamais.

### `base64.encode` / `base64.decode` {#base64encode--base64decode}

goja n'a pas de `btoa`/`atob` (ce sont des API de navigateur, pas partie d'ECMAScript),
donc un script qui doit construire un en-tête d'authentification `Basic` ou décoder un token
base64 n'a rien d'intégré pour cela. `base64.encode`/`base64.decode` comblent cette seule lacune :

| Fonction | Signature | Notes |
|---|---|---|
| `base64.encode` | `(text: string) => string` | Encodage standard avec remplissage (`StdEncoding`) — l'encodage qu'exige l'authentification HTTP Basic |
| `base64.decode` | `(text: string) => string` | **Lève une exception** sur une entrée malformée — il ne renvoie jamais une chaîne vide ou partielle |

```js
base64.encode("user:pass") === "dXNlcjpwYXNz"; // true
```

Le comportement de `decode` qui lève sur une entrée malformée est délibéré : une chaîne
silencieusement vide sur une valeur mal typée ou tronquée transformerait un identifiant cassé en
un contrôle qui sonde avec un mot de passe vide et rapporte `"down"` — sans rien dans le script
même qui indique pourquoi. Une erreur levée remonte comme `"error"`
avec le message dans `output.error`, ce qui est l'issue honnête pour « cette entrée n'était pas du
base64 valide ».

**Texte uniquement.** Les chaînes goja sont UTF-16 ; la sortie de `decode` n'a de sens que pour du
texte qui était à l'origine du texte (une paire `user:pass`, un token JSON) — un binaire arbitraire
ne survit pas à un aller-retour dans une chaîne JS. Chaque usage sur cette page est exactement ce
type de texte. Pour du trafic réellement binaire — une requête DNS, un paquet RCON, une trame avec
préfixe de longueur — utilisez le `encoding: "hex"` des handles de socket
([`tcp`](#tcp), [`udp`](#udp), [`websocket`](#websocket)), qui est la seule représentation qui
survit intacte à la frontière.

### `http.<method>(url, options)` {#httpmethodurl-options}

`http.get/post/put/patch/delete/head(url, options)` effectue une requête. Ces fonctions sont
**sans état** — rien ne passe d'un appel au suivant. Pour un flux qui a besoin de cookies entre les
appels, voir [`http.session()`](#httpsession) ci-dessous.

**Options**

| Option | Type | Défaut | Signification |
|---|---|---|---|
| `body` | chaîne | — | Corps de la requête |
| `headers` | objet | — | En-têtes de la requête, `{name: value}` |
| `followRedirects` | booléen | `true` | `false` renvoie le 3xx lui-même, avec `Location` intact, au lieu de le suivre |
| `maxRedirects` | nombre | `10` | Sauts de redirection à suivre ; plafonné à 10 |
| `redirectHostPolicy` | chaîne | `"any"` | `"same-host"` refuse tout saut de redirection dont l'hôte de l'URL diffère de celui du saut précédent — `resp.error` rapporte `redirect to different host refused` et le saut refusé n'est jamais établi. Une valeur inconnue est une erreur, pas un retour silencieux à `"any"` |
| `timeout` | chaîne de durée ou nombre de ms | le timeout propre du contrôle | Jamais plus long que le timeout propre du contrôle, quel que soit ce qui est demandé |

**Redirections et secrets.** Lorsque le contrôle a des `secrets`, un saut de redirection qui
quitte l'origine de la première requête (autre hôte, autre port, ou une rétrogradation https →
http) ne porte que des en-têtes génériques : `Accept`, `Accept-Encoding`,
`Accept-Language`, `Content-Type`, `User-Agent` et `Cache-Control`. Tout autre en-tête que le
script a défini est abandonné, puisqu'il peut contenir un secret sous forme encodée (base64, hex,
percent-encoding) — et un en-tête conservé dont la valeur contient un secret brut est abandonné
aussi. Les noms abandonnés (jamais leurs valeurs) sont listés dans le `redirectDroppedHeaders` de
la réponse et dans la sortie du contrôle comme `redirect_dropped_secret_headers`. Une
référence `${param:…}` ou `${env:…}` dans `env` ou dans le script compte comme un secret : une
fois résolue elle porte une valeur réelle, donc un contrôle qui en détient une est traité comme un
contrôle avec `secrets`, et un en-tête contenant la valeur résolue est abandonné. Un contrôle sans
secrets ni références envoie ses en-têtes inchangés.

Quoi que détienne le contrôle, un saut qui quitte l'origine de la première requête ne porte jamais
`Referer` (il répéterait l'URL précédente, sa chaîne de requête et tout secret qu'elle contient),
et un 307 ou 308 qui renverrait un corps de requête n'est suivi qu'au sein de cette origine. Vers
une autre origine il n'est pas suivi : le script reçoit lui-même la réponse 307/308, avec
`redirectBodyWithheld: true`, et la sortie du contrôle rapporte `redirect_body_withheld: true`.

**Réponse**

| Champ | Signification |
|---|---|
| `statusCode` | Statut HTTP de la réponse finale |
| `body` | Corps de la réponse, plafonné à 1 Mo |
| `headers` | En-têtes de la réponse, **clés canoniques** (`Content-Type`, `Set-Cookie`) — une valeur unique est une chaîne, un en-tête répété est un tableau |
| `url` | L'URL finale, après toute redirection suivie |
| `redirects` | La chaîne parcourue : `[{statusCode, location}]`, vide quand rien n'a été suivi |
| `redirectDroppedHeaders` | Noms des en-têtes qu'un saut de redirection inter-origines a abandonnés pour un contrôle avec `secrets` ou références `${param:…}` / `${env:…}` (voir ci-dessus) — présent seulement quand un en-tête a été abandonné |
| `redirectBodyWithheld` | `true` quand un 307/308 vers une autre origine n'a pas été suivi parce qu'il aurait renvoyé le corps de la requête (voir ci-dessus) — présent seulement quand vrai |
| `duration` | Millisecondes |
| `tunneled` | `true` quand le contrôle a un `tunnelCheckUid` et que la requête a été établie par lui — présent seulement quand vrai, pour que la forme d'une réponse non tunnellée soit inchangée. Voir [Exécution via un tunnel SSH](#running-through-an-ssh-tunnel) |
| `error` | Présent **à la place de** tous les champs ci-dessus quand la requête n'a même pas pu être faite (échec DNS, connexion refusée, …) — vérifiez toujours `resp.error` avant de lire `resp.statusCode` |

```js
var resp = http.get(env.BASE_URL + "/health");
if (resp.error) {
  return { status: "error", output: { error: resp.error } };
}
```

S'arrêter à une redirection est ce qui rend un flux de type OAuth vérifiable — le
`302` portant `code=` **est** le signal de succès là, et le suivre ne vous poserait que sur la page
d'erreur (non authentifiée) propre de la partie prenante :

```js
var r = http.get(authorizeUrl, { followRedirects: false });
return { status: r.statusCode === 302 && /code=/.test(r.headers.Location) ? "up" : "down" };
```

### `http.session()` {#httpsession}

`http.session()` renvoie un objet avec les mêmes six verbes, plus
`cookies(url)`, tous adossés à **un seul pot à cookies**. Les cookies posés par un appel —
y compris ceux posés *au cours* d'une chaîne de redirections, qu'un appel nu `http.*` ne peut pas
porter même en son sein — sont transportés jusqu'au suivant :

```js
var s = http.session();
var page = s.get(env.BASE_URL + "/auth"); // Set-Cookie captured
var r = s.post(page.url, {
  body: "user=" + env.USERNAME + "&pass=" + encodeURIComponent(secrets.PASSWORD),
  headers: { "Content-Type": "application/x-www-form-urlencoded" },
  followRedirects: false,
});
return { status: r.statusCode === 302 ? "up" : "down" };
```

`s.cookies(url)` renvoie les cookies qui seraient envoyés à cette URL, sous la forme
`[{name, value, domain, path}]`, pour des assertions. Le pot est propre à l'exécution — il n'est
jamais persisté entre les exécutions — et borné (100 cookies, 4 Ko chacun) pour qu'une cible mal
comportée ne puisse pas faire croître sans limite la mémoire d'un contrôle.

Chaque appel `http.*` — session ou non — compte dans le même budget de 20 appels que
`solidping.*` ci-dessous.

### `browser` {#browser}

`browser.open()` donne à un script une **vraie page Chrome headless** à piloter — le même Chrome
que le [type de contrôle `browser`](./check-types.md#browser) utilise, via le même plafond de
concurrence et le même contexte isolé (incognito). C'est ce qui permet à un script de se connecter
via un formulaire piloté par JavaScript, d'attendre un rendu côté client, et de lire ce qu'un
utilisateur verrait réellement.

Il est volontairement petit. Pas d'onglets, de frames, de téléchargements, de téléversements,
d'interception de requêtes, de surcharges d'en-têtes/UA, d'émulation de viewport, de vidéo ni de
tracing ; `page.evaluate()` est l'échappatoire pour tout ce que le tableau n'a pas. Ce n'est pas
Playwright et ne tente pas de le devenir.

Un `selector` est un sélecteur CSS (`#email`, `button[type=submit]`, `h1`), apparié avec
`querySelector` : le premier élément gagne. XPath et l'appariement par texte ne sont pas pris en
charge.

| Appel | Renvoie | Notes |
|---|---|---|
| `browser.open()` | `page` | Acquiert un créneau navigateur, ouvre un contexte et un onglet isolés neufs. **Lève une exception** — voir ci-dessous. |
| `page.basicAuth(username, password, { origin? })` | `{ ok, error? }` | Arme des identifiants HTTP Basic pour le **prochain** `page.goto()`. Répondu seulement pour l'origine de cette URL (ou de `origin`, comme `"https://staging.acme.com"`), au plus deux fois, puis la navigation échoue avec `basic auth rejected by <origin>`. Appelez-le avant `goto`. Voir ci-dessous. |
| `page.goto(url)` | `{ ok, url, title, duration, error? }` | Navigue et attend `body`. `url` doit être `http`/`https`. `url` dans le résultat est l'URL **après** redirections ; il n'y a volontairement **pas de code de statut** — lisez-en un avec `page.evaluate` ou `http.get`. |
| `page.waitFor(selector, { timeout? })` | `{ ok, duration, error? }` | Attend que le sélecteur devienne visible. `timeout` est une chaîne de durée (`"10s"`) ou un nombre de ms, borné au temps restant du script. |
| `page.click(selector)` | `{ ok, error? }` | Clique le premier élément correspondant, en le défilant dans la vue. |
| `page.fill(selector, text)` | `{ ok, error? }` | Vide le champ et **envoie des touches**, pour qu'un champ contrôlé React/Vue voie de vrais événements d'entrée. |
| `page.press(selector, key)` | `{ ok, error? }` | Envoie une touche — `"Enter"`, `"Tab"`, `"Escape"`, une flèche, ou un caractère unique. |
| `page.check(selector)` / `page.uncheck(selector)` | `{ ok, error? }` | Met une case/radio dans l'état demandé : ne clique que si l'état diffère, puis l'affirme. |
| `page.select(selector, option)` | `{ ok, error? }` | Choisit une option d'un `<select>`, appariée par valeur puis par texte visible, et déclenche `input` + `change`. |
| `page.submit(selector)` | `{ ok, error? }` | Appelle `requestSubmit()` sur le formulaire (ou le formulaire possédant l'élément), pour que la validation et les gestionnaires de soumission s'exécutent. |
| `page.text(selector)` | `{ ok, text, error? }` | Texte visible du premier élément correspondant, plafonné à 1 Mo. |
| `page.evaluate(expression)` | `{ ok, value, error? }` | Exécute l'expression **dans la page** (vrai DOM, origine de la page) et renvoie sa valeur JSON-sérialisable ; une Promise renvoyée est attendue. Une exception levée dans la page donne `{ ok: false, error }`. Plafonné à 1 Mo. |
| `page.url()` | `string` | URL actuelle de la frame supérieure — c'est ainsi que vous affirmez que vous avez atterri sur `/dashboard`. |
| `page.cookies()` | `[{ name, value, domain, path, secure, httpOnly, expires }]` | Les cookies de la page, pour qu'une session établie par le navigateur puisse être remise à `http.*` — voir l'exemple ci-dessous. |
| `page.screenshot()` | `{ ok, error? }` | Joint une capture de la page au résultat — voir ci-dessous. |
| `page.close()` | `undefined` | Élimine la page et libère le créneau. Appelé pour vous quand le script se termine ; l'appeler deux fois est un no-op. |

**Sélecteurs.** Chaque argument `selector` accepte un préfixe de style Playwright :

| Préfixe | Signification |
|---|---|
| aucun, ou `css=` | Sélecteur CSS (`"button"` est la balise CSS) |
| `text=` | Texte visible d'un bouton, d'un lien, d'un `[role=button]`, d'un `input[type=submit\|button]` (sa valeur), puis le texte propre de tout élément |
| `label=` | Le contrôle de formulaire d'un `<label>` (`for=`, imbrication, `aria-label`, `aria-labelledby`), `placeholder` en dernier recours |
| `name=` | `[name="..."]` |
| `auto=` | Essaie CSS, puis `name=`, `label=`, `text=` ; la première stratégie avec une correspondance gagne. Destiné aux imports |
| `aria/Name` ou `aria/Name[role="button"]` | Syntaxe du Chrome DevTools Recorder : nom accessible (et rôle), calculé par l'arbre d'accessibilité de Chrome |
| `xpath/<expr>` | Syntaxe du Chrome Recorder : une expression XPath (`xpath///button[2]`) |
| `pierce/<css>` | Syntaxe du Chrome Recorder : du CSS qui descend aussi dans les shadow roots ouverts |
| `text/<text>` | Syntaxe du Chrome Recorder : identique à `text=` |

Chaque argument sélecteur accepte aussi un **tableau de secours**, essayé dans l'ordre : la
première entrée qui résout vers exactement un élément visible gagne, et une entrée ambiguë ou
manquante est passée quand une entrée ultérieure est unique. Quand aucune ne qualifie, l'erreur
liste chaque entrée avec son nombre de correspondances.

```js
page.click(["aria/Sign in", "#login > button", "xpath///button[2]"]);
```

L'appariement ignore la casse et les espaces superflus ; une correspondance exacte l'emporte sur
une correspondance « contient ». Seuls les éléments visibles comptent, et il doit y en avoir
exactement un qui correspond : aucune correspondance est une erreur, et une ambiguïté aussi
(`text="Save" matches 3 elements, make it more specific`).

```js
var page = browser.open();
page.goto(env.BASE_URL + "/login");
page.fill("label=Email", env.USERNAME);
page.fill("label=Password", secrets.PASSWORD);
page.click("text=Sign in");
```

**Authentification HTTP Basic.** Un site derrière une authentification Basic (un environnement de
staging, par exemple) fait lever à Chrome une invite de connexion qu'une page headless ne peut pas
répondre. Appelez `page.basicAuth()` avant `page.goto()`, avec les identifiants conservés dans
[`secrets`](#script-parameters-env-and-secrets) :

```js
var page = browser.open();
page.basicAuth(secrets.USER, secrets.PASSWORD);
var nav = page.goto("https://staging.acme.com/");
if (!nav.ok) return { status: "down", output: { error: nav.error } };
```

Les identifiants ne sont répondus **que pour une seule origine** (schéma, hôte et port) :
l'origine de l'URL du prochain `page.goto()`, ou l'option `origin`. Un challenge venant de toute
autre origine (un CDN, un script d'analytics, une iframe) est annulé, pour que le mot de passe ne
soit jamais envoyé là, et celui d'un proxy l'est aussi. Des identifiants erronés sont essayés au
plus deux fois : `goto` renvoie alors `{ ok: false, error: "basic auth
rejected by https://staging.acme.com" }`, une erreur qui nomme l'origine et jamais le nom
d'utilisateur ni le mot de passe. Ne mettez pas `user:pass@` dans l'URL à la place : Chrome le
retire pour les sous-ressources et il apparaît dans `page.url()` et dans les résultats. Un nom
d'utilisateur ou un mot de passe qui n'est pas une chaîne (un `secrets.NAME` mal orthographié)
lève une exception.

**Les échecs de la cible renvoient, les échecs d'infrastructure lèvent.** Un sélecteur jamais
apparu, une page qui a levé une exception, une navigation qui a échoué — tous reviennent sous la
forme `{ ok: false, error }`, pour que le script garde le droit de décider si cela signifie
`down`. Seule la panne de *notre* infrastructure (pas de Chrome sur ce worker, la connexion CDP qui
meurt en plein script, la page déjà fermée) lève, ce que le runtime rapporte comme `error` — voir
[Contrat de résultat](#result-contract). C'est la même séparation que fait `http.*` avec son
retour `{ error }`.

**Une page par exécution.** Un second `browser.open()` lève une exception, y compris après un
`page.close()` : la page est une ressource que ce script a déjà dépensée. Le créneau est détenu de
`open()` à `close()` — un script détenant une page *est* un contrôle navigateur en vol — donc sur
un worker saturé `open()` attend dans le timeout propre du contrôle puis rapporte
`timed out waiting for a free browser slot`, exactement comme le fait un contrôle navigateur.

**Pas de Chrome, pas de page.** `browser.open()` lève une exception quand ce worker n'a pas de
navigateur, et le contrôle rapporte `error`, jamais `down` — votre site supervisé n'est pas mis en
cause par le fait que notre sidecar est en panne. Donnez à chaque région qui exécute des contrôles
`js` un sidecar headless-shell (le `docker-compose.dev.yml` du dépôt en a un), ou épinglez ces
contrôles à des régions dont la liste de capacités montre `browser` ; un contrôle `js` est
ordonnancé comme un contrôle `js`, donc rien ne le route pour vous vers une région capable de
navigateur. Un opérateur qui a désactivé le type de contrôle `browser`
(`checkers.enabled`/`checkers.disabled`) le désactive ici aussi, avec le même message.

**Captures d'écran.** `page.screenshot()` joint une capture aux diagnostics du résultat, via les
mêmes plafonds de taille et de temps qu'utilise la capture d'un contrôle navigateur. C'est le
**dernier** appel réussi qui gagne, donc un premier « avant » peut être écrasé par celui pris au
moment où vous décidez que la cible est en panne. La capture n'est **conservée que lorsque le
statut final est `down` ou `timeout`** — les verdicts pour lesquels un contrôle navigateur en garde
une — et écartée sinon, pour qu'une prise de vue sur une exécution `up` ne coûte qu'un aller-retour
CDP et rien d'autre. Comme pour un contrôle navigateur, l'image est ce que la page montrait quand
*le script l'a demandé*, pas une frame de l'instant de l'échec — et, comme pour un contrôle
navigateur, c'est une image **WebP** du **premier écran seulement** : la page est disposée dans une
fenêtre 1280x800 et la capture est ce viewport, pas la page entière. Ni le format ni la taille ne
sont sélectionnables depuis le script.

La capture apparaît sur la carte **Screenshots** de la page du contrôle, avec les mêmes règles que
celle d'un [contrôle navigateur](./check-types.md#browser-screenshots). **Capture
now** exécute le script une fois et conserve son dernier `page.screenshot()` quel que soit le
verdict, pour qu'une exécution `up` puisse aussi être photographiée. Un script qui n'appelle jamais
`page.screenshot()` ne produit rien, à la demande ou non.

**Plancher de période.** Un script qui appelle `browser.open(` est tenu au minimum de période de
**1m** du contrôle `browser` au lieu des 30 s du type `js`, décidé à la sauvegarde du contrôle. Une
exécution headless coûte des secondes et détient un des quatre créneaux ; sans ce plancher, un tel
contrôle affamerait chaque contrôle navigateur voisin.

### `rdp` {#rdp-object}

`rdp.connect(options)` donne à un script un **vrai bureau Windows interactif** à piloter — le même
chemin de connexion que le [type de contrôle RDP](./check-types.md#rdp-remote-desktop) utilise, via
son propre plafond de concurrence (`rdp.connect` est **toujours** une connexion authentifiée ; il
n'existe pas de variante pré-authentification de l'objet). C'est ce qui permet à un script de se
connecter à un bureau Windows, d'attendre qu'il se stabilise, de cliquer et taper, et d'affirmer ce
qu'un utilisateur verrait réellement.

Les assertions v1 sont **en pixels seulement** : `pixel`, `regionHash`, `waitForStable`,
`waitForChange`. L'appariement de gabarits et l'OCR sont hors périmètre (ils exigent cgo ou un
sidecar, ce que SolidPing interdit).

| Appel | Renvoie | Notes |
|---|---|---|
| `rdp.connect({ host, username, password, domain?, width?, height? })` | `session` | Se connecte, exécute CredSSP/NLA, termine la séquence de connexion. Les échecs d'authentification et les dépassements de créneau **renvoient** `{ ok: false, failureCode?, timedOut? }` ; les bugs du script et l'infrastructure **lèvent**. `width`/`height` valent 1280x800 par défaut. |
| `session.waitForStable({ quietMs?, timeout? })` | `{ ok, duration, error? }` | Bloque jusqu'à ce que l'écran n'ait eu aucune mise à jour pendant `quietMs` (défaut 2000), borné par le timeout. Une connexion figée expire. |
| `session.waitForChange(timeoutMs)` | `{ ok, error? }` | Bloque jusqu'à ce qu'une nouvelle mise à jour arrive après la stabilité — c'est ainsi que vous affirmez qu'un écran de connexion bloqué n'a jamais repeint. L'expiration du timeout est `{ ok: false, error }`, une valeur que le script décide. |
| `session.click(x, y)` | `{ ok, error? }` | Déplace le pointeur et presse+relâche le bouton **gauche**. |
| `session.rightClick(x, y)` / `session.doubleClick(x, y)` | `{ ok, error? }` | Bouton droit ; double-clic. |
| `session.move(x, y)` | `{ ok, error? }` | Repositionne le pointeur sans presser. |
| `session.type(text)` | `{ ok, error? }` | Envoie le texte comme **événements d'entrée Unicode** (`TS_UNICODE_KEYBOARD_EVENT`), pour que la disposition clavier de la cible importe peu. |
| `session.key("ctrl+alt+end")` / `"win+r"` / `"enter"` | `{ ok, error? }` | Touches et combinaisons nommées via des **scancodes** — modificateurs maintenus, dernière touche pressée+relâchée, modificateurs relâchés en ordre inverse. |
| `session.pixel(x, y)` | `{ ok, r, g, b, error? }` | Un pixel sous la forme `{ r, g, b }`. Des coordonnées hors bornes donnent `{ ok: false, error }`. |
| `session.regionHash(x, y, w, h)` | `{ ok, hash, error? }` | Hachage FNV-1a stable d'un rectangle du framebuffer — les mêmes pixels visibles donnent le même hachage entre exécutions et workers. |
| `session.screenshot()` | `{ ok, error? }` | Joint une capture PNG aux diagnostics du résultat — les règles du navigateur : le dernier appel gagne, conservé seulement sur `down`/`timeout`. |
| `session.logoff()` | `{ ok, error? }` | Demande au **serveur** de mettre fin à la session (TS_SHUTDOWN_REQUEST). |
| `session.disconnect()` | `{ ok }` | Abandonne seulement le transport — la session survit jusqu'à ce que la politique d'inactivité du serveur la termine. |
| `session.close()` | `undefined` | Alias de `logoff()`, par parité avec `browser`. |

**Chaque session authentifiée est une vraie connexion interactive Windows** — les mêmes
[avertissements opérationnels](./check-types.md#authenticated-runs-are-real-windows-logons) que le
contrôle s'appliquent : chargement de profil, scripts de connexion/GPO, une licence RDS, un
utilisateur possiblement déconnecté, une entrée dans le journal d'événements Sécurité par
exécution. Utilisez un compte de supervision dédié. Gardez l'intervalle long : **le plancher de
période est de 15 minutes** pour tout script qui appelle `rdp.connect(`, décidé à la sauvegarde du
contrôle — plus strict que le plancher navigateur, et il l'emporte quand un script utilise les
deux.

**Fin de session.** `logoff()` et `disconnect()` sont tous deux explicites. Un script qui se
termine sans appeler l'un ni l'autre reçoit une déconnexion — le défaut du contrôle — et le créneau
est libéré quand le script se termine quoi qu'il ait fait, pour qu'un `return` précoce, une
exception ou une interruption ne fuie jamais une session.

### `vnc` {#vnc-object}

`vnc.connect(options)` donne à un script un **bureau VNC en direct** à piloter, le miroir de
[`rdp`](#rdp-object) pour le [type de contrôle VNC](./check-types.md#vnc).
Il s'authentifie comme le contrôle le fait (VeNCrypt, Apple Remote Desktop avec un
`username`, authentification VNC) ou se connecte à un serveur sans mot de passe,
maintient le framebuffer à jour et permet à un script de cliquer, taper et affirmer ce qu'un
utilisateur verrait. Les assertions sont **en pixels seulement**, comme pour `rdp`.

| Appel | Renvoie | Notes |
|---|---|---|
| `vnc.connect({ host, port?, username?, password?, tlsVerify?, timeout? })` | `session` | `port` vaut 5900 par défaut. `username` active VeNCrypt Plain et Apple Remote Desktop ; `tlsVerify` (désactivé par défaut) vérifie le certificat VeNCrypt. Les échecs de connexion et d'authentification **renvoient** `{ ok: false, error, failureCode?, timedOut? }` ; les bugs du script (pas de `host`, un second `connect`) et l'infrastructure **lèvent**. |
| `session.waitForStable({ quietMs? })` | `{ ok, duration, error? }` | Bloque jusqu'à ce qu'aucune mise à jour du framebuffer ne soit arrivée pendant `quietMs` (défaut 2000). |
| `session.waitForChange(timeoutMs)` | `{ ok, error? }` | Bloque jusqu'à ce qu'une nouvelle mise à jour arrive. L'expiration du timeout est `{ ok: false, error }`, une valeur que le script décide. |
| `session.click(x, y)` / `rightClick` / `doubleClick` | `{ ok, error? }` | Presse et relâche le bouton gauche / droit (le double-clic est deux paires). |
| `session.move(x, y)` | `{ ok, error? }` | Repositionne le pointeur sans presser. |
| `session.type(text)` | `{ ok, error? }` | Une touche pressée/relâchée par caractère, en X keysyms (Latin-1 directement, tout le reste comme keysym Unicode). |
| `session.key("ctrl+alt+delete")` / `"enter"` / `"f5"` | `{ ok, error? }` | Touches et combinaisons nommées : modificateurs maintenus, relâchés en ordre inverse. Noms : `enter`, `esc`, `tab`, `space`, `backspace`, `delete`, `insert`, `home`, `end`, `pgup`, `pgdn`, flèches, `f1`-`f12`, `ctrl`, `alt`, `shift`, `win`/`super`, ou un caractère. |
| `session.pixel(x, y)` | `{ ok, r, g, b, error? }` | Un pixel. Hors bornes : `{ ok: false, error }`. |
| `session.regionHash(x, y, w, h)` | `{ ok, hash, error? }` | Hachage FNV-1a stable d'un rectangle. |
| `session.screenshot()` | `{ ok, error? }` | Joint un PNG aux diagnostics du résultat (règles du navigateur : le dernier appel gagne, conservé sur `down`/`timeout`). |
| `session.disconnect()` / `session.close()` | `{ ok }` / `undefined` | Ferme la connexion. VNC n'a pas de logoff : la session de bureau continue de tourner. |

Un script peut ouvrir **une** session VNC par exécution et appeler au plus 100 méthodes de
session. La connexion est toujours ouverte partagée, pour qu'un visualiseur existant ne soit pas
déconnecté, et elle est fermée quand le script se termine quoi qu'il ait fait.
Contrairement à `rdp`, VNC n'a pas de plancher de période : rien n'est connecté, il s'attache à un
écran en cours d'exécution.

```js
var s = vnc.connect({ host: "kiosk.acme.com", password: "secret" });
if (!s.ok) { return { status: "down", output: { error: s.error } }; }
s.waitForStable();
var before = s.regionHash(0, 0, 200, 100).hash;
s.click(100, 50);
s.type("hello");
var changed = s.waitForChange(3000);
return { status: changed.ok ? "up" : "down", output: { before: before } };
```

### `tcp` {#tcp}

`tcp.connect(address, options)` donne à un script une **connexion TCP en direct** à piloter : se
connecter une fois, écrire, lire, décider en JavaScript quoi envoyer ensuite, réécrire, fermer. C'est
la différence entre « le port est-il ouvert » — ce que
[`solidping.tcp()`](#solidpingtypeconfig--solidpingchecktype-config) répond déjà — et une
*conversation* : un `AUTH` Redis puis `PING`, une poignée de main challenge-réponse, un protocole
binaire avec préfixe de longueur.

Chaque appel **bloque et renvoie une valeur**. Il n'y a pas d'événements, ni de callbacks ni de
promises : le runtime n'a pas de boucle d'événements, et `sleep` et `http.*` se comportent de la
même manière.

`address` est `host:port`, exactement comme la config du contrôle `tcp`.

**Options de `tcp.connect`**

| Option | Type | Défaut | Signification |
|---|---|---|---|
| `timeout` | chaîne de durée ou nombre de ms | le temps restant du contrôle | Budget de connexion *et* de poignée de main TLS, borné au timeout propre du contrôle et ne l'élargissant jamais |
| `tls` | booléen | `false` | Enveloppe la connexion dans TLS une fois connecté |
| `tlsVerify` | booléen | `true` | `false` saute la vérification du certificat — le `tls_verify: false` du contrôle `tcp` |
| `tlsServerName` | chaîne | partie hôte de `address` | Nom SNI / de vérification |
| `ipVersion` | `"auto"`, `"ipv4"`, `"ipv6"` | `"auto"` | Famille d'adresses, résolue et sélectionnée exactement comme le checker `tcp` le fait |

**Champs du handle**

| Champ | Signification |
|---|---|
| `ok` | La connexion est-elle montée ? **Vérifiez toujours ceci en premier** — chaque méthode sur un handle en échec renvoie `{ ok: false, error: "not connected" }` |
| `error` | Pourquoi elle n'est pas montée, quand `ok` est faux |
| `class` | Classe d'atteignabilité d'une connexion échouée — `connection-refused`, `connect-timeout`, `network-unreachable`, `host-unreachable`. Absent quand l'échec n'a pas de classe (un nom qui ne résout pas n'a pas d'adresse à tracer) |
| `remoteAddr` | Le `ip:port` réellement établi |
| `ipVersion` | `ipv4` ou `ipv6` |
| `connectDuration` | Millisecondes |
| `tls` | `{ version, cipherSuite }` — les mêmes chaînes que rapporte le contrôle `tcp` — seulement quand `tls: true` |
| `tunneled` | `true` quand la connexion est passée par un tunnel SSH ; `remoteAddr` et `ipVersion` sont alors absents |

**Méthodes du handle**

| Appel | Renvoie | Notes |
|---|---|---|
| `write(data, { encoding?, timeout? })` | `{ ok, bytes, duration, error? }` | Une écriture. `encoding` vaut `text` (défaut), `escaped` (`\r`, `\n`, `\xNN`) ou `hex`. Plafonné à 64 Ko par appel. |
| `read({ until?, bytes?, pattern?, maxBytes?, encoding?, timeout? })` | `{ ok, data, bytes, duration, timedOut, eof, error? }` | Accumule jusqu'à ce que le critère soit rempli — voir ci-dessous. |
| `close()` | `{ ok: true }` | Idempotent et **non compté**. Appelé pour vous quand le script se termine. |

`read` prend **au plus un** critère :

- `until: "\r\n"` — accumuler jusqu'à ce que le délimiteur apparaisse.
- `bytes: 4` — lire exactement quatre octets.
- `pattern: "^\\+OK"` — accumuler jusqu'à ce que le motif RE2 corresponde, la sémantique
  `expect_pattern` du contrôle `tcp`.
- aucun — renvoyer le prochain morceau que le noyau remet, quelle qu'en soit la taille.

`maxBytes` borne l'accumulation pour ce seul appel (défaut 64 Ko, plafond
1 Mo). L'atteindre sans correspondance donne `{ ok: false, error: "no match in the
first N bytes of the reply" }` avec les `data` accumulées intactes. `encoding`
choisit comment `data` revient : `text` (défaut) ou `hex`.

### `udp` {#udp}

`udp.open(address, options)` renvoie un handle sur un socket UDP **connecté** — un datagramme par
appel, car un datagramme est l'unité. Options : `timeout`
(résolution seulement ; l'UDP n'a pas de poignée de main) et `ipVersion`. Champs du handle : `ok`,
`error`, `class`, `remoteAddr`, `ipVersion`.

| Appel | Renvoie | Notes |
|---|---|---|
| `send(data, { encoding?, timeout? })` | `{ ok, bytes, duration, error? }` | Un datagramme. Mêmes noms d'`encoding` que le `write` de `tcp`. |
| `receive({ timeout?, encoding?, maxBytes? })` | `{ ok, data, bytes, duration, timedOut, error? }` | Un datagramme. Un datagramme plus long que `maxBytes` (défaut 64 Ko, qui est aussi le maximum du protocole) est tronqué et `bytes` rapporte ce qui a été conservé. |
| `close()` | `{ ok: true }` | Idempotent, non compté. |

Il n'y a volontairement **pas de `until`** : l'UDP est basé sur les messages, et un script qui
veut plusieurs datagrammes boucle. Passer `until`, `bytes` ou `pattern` à
`receive` est une erreur plutôt qu'une option ignorée silencieusement.

Un socket UDP connecté fait remonter une ICMP port-unreachable sur l'appel **suivant**,
comme le fait le système d'exploitation — `receive` la rapporte comme
`{ ok: false, error, class: "connection-refused" }` plutôt que comme un timeout,
ce qui fait la différence entre « rien n'écoute » et « le service est lent ».

**L'UDP ne peut pas être tunnellé.** Un forward SSH `direct-tcpip` ne transporte que du TCP, donc
`udp.open` sous un tunnel renvoie `{ ok: false, error: "UDP cannot be
tunneled…" }` et n'établit jamais — il ne retombe pas discrètement sur une sonde depuis le réseau
propre du worker.

### `websocket` {#websocket}

`websocket.connect(url, options)` effectue la poignée de main et renvoie un handle sur la connexion
en direct. `url` est `ws://` ou `wss://`. Options : `headers`
(`{name: value}`), `timeout` (budget de la poignée de main) et `tlsVerify` (défaut `true` ;
`false` est le `tls_skip_verify` du contrôle `websocket`).

Champs du handle : `ok`, `error`, `class`, `connectDuration`, `tunneled`, et
`statusCode` — le statut HTTP de la poignée de main quand le serveur a répondu du tout
(`101` en succès, le statut de rejet sinon), absent quand l'établissement n'a jamais atteint un
serveur. Un `401` sur l'upgrade et une connexion qui n'a rien atteint sont deux incidents
différents, et c'est ce qui les distingue.

**Redirections de la poignée de main.** Une poignée de main qui répond par une redirection est
suivie avec la même règle que `http.*`, jusqu'à 10 sauts (un 11e échoue avec une erreur
`too many redirects` au lieu de boucler jusqu'au timeout). Un saut vers
une autre origine (autre hôte, port ou schéma, un upgrade `ws` -> `wss` excepté)
ne porte jamais `Authorization`, `Proxy-Authorization`, `Cookie` ni `Referer`,
et, quand le contrôle a des `secrets`, il ne porte aucun des `headers` du script excepté les
en-têtes génériques listés pour `http.*` ci-dessus dont la valeur ne contient pas de secret. Une
redirection de `wss` vers `ws` est refusée, sur tout hôte. Les noms des en-têtes qu'un
saut a abandonnés (jamais leurs valeurs) sont dans le `redirectDroppedHeaders` du handle
et dans la sortie du contrôle comme `redirect_dropped_secret_headers`, pour qu'une poignée de main
qui échoue à la nouvelle origine faute de sa clé s'explique elle-même.

| Appel | Renvoie | Notes |
|---|---|---|
| `send(data, { type?, encoding?, timeout? })` | `{ ok, bytes, duration, error? }` | `type` vaut `text` (défaut) ou `binary` ; `encoding` décode `data` d'abord, pour qu'une trame binaire soit `send("cafe", { type: "binary", encoding: "hex" })`. |
| `receive({ timeout?, encoding?, maxBytes? })` | `{ ok, type, data, bytes, duration, timedOut, eof?, error? }` | Une trame. Les pings sont répondus pendant la lecture, pour qu'un script ne voie jamais une trame de contrôle. |
| `close({ code?, reason? })` | `{ ok: true }` | Code par défaut `1000`. Idempotent, non compté. |

`maxBytes` est appliqué comme limite de lecture pour cet appel ; une trame au-delà échoue et
la connexion est fermée par la bibliothèque, ce que le handle reflète à l'appel suivant. **Un
`receive` qui atteint son `timeout` par appel ferme aussi la
connexion** — une trame à moitié lue ne peut pas être reprise — donc contrairement à un handle
`tcp`, un handle WebSocket est fini une fois qu'un `receive` expire. `timedOut: true` reste
une valeur renvoyée, pas une exception : le script décide de ce que signifie un flux silencieux.

### Sockets : ce qui est renvoyé et ce qui est levé {#socket-errors}

La même séparation que fait `browser`, pour la même raison. Un échec qui est le verdict de la
**cible** revient comme une valeur ; un échec qui est celui de **l'opérateur**
ou du **runtime** lève.

Renvoyé comme `{ ok: false, error, … }` :

- Les échecs de connexion de toute sorte — refus, réinitialisation, irresolvable, timeout de
  connexion, échec de poignée de main TLS, poignée de main WebSocket rejetée.
- Les échecs de lecture et d'écriture après connexion — le pair a fermé (`eof: true`), une
  réinitialisation, le `timeout` par appel (`timedOut: true`, **avec les `data` partielles
  accumulées jusque-là**), le plafond d'octets atteint sans correspondance.
- Une valeur d'option invalide : une chaîne `timeout` mauvaise, un `encoding` inconnu, un
  `pattern` qui ne compile pas, deux critères de lecture à la fois.
- Un refus de budget (voir [Limites](#limits)).

Levé, pour que le contrôle rapporte `error` ou `timeout` :

- Un transport que l'opérateur a **désactivé** sur ce serveur
  (`checkers.enabled`/`checkers.disabled`), avec le même message que le portail des sous-contrôles
  émet. Un script ne récupère pas un type de contrôle qu'un opérateur a coupé.
- L'expiration de **l'échéance propre du contrôle** pendant qu'un appel est bloqué. C'est un
  `timeout`, pas une erreur de script — et c'est distinct du `timeout`
  par appel, qui est une valeur. Quoi que le script ait ouvert est éliminé en sortie, pour que rien
  ne fuie.

### `solidping.<type>(config)` / `solidping.check(type, config)` {#solidpingtypeconfig--solidpingchecktype-config}

Exécute la logique d'un autre type de contrôle en interne et renvoie son résultat, sans
créer un contrôle séparé. `config` est le même jeu de clés que le document config-as-code de ce
type de contrôle (voir [Check Types](./check-types.md)).

```js
var result = solidping.http({ url: "https://api.acme.com/health" });
// result: { status, duration, metrics, output }
```

Des wrappers typés existent pour chaque type sous-contrôlable :
`solidping.http/tcp/dns/ssl/icmp/smtp/udp/ssh/pop3/imap/websocket/postgresql/ftp/sftp/domain(config)`,
plus le générique `solidping.check(type, config)` qui prend le nom du type en chaîne.

- `js` et `heartbeat` ne peuvent pas servir de sous-contrôle — appeler l'un ou l'autre renvoie un
  résultat d'erreur nommant le type, plutôt que de récurser ou de se suspendre.
- Un type de contrôle désactivé sur ce serveur
  (`checkers.enabled`/`checkers.disabled`) renvoie aussi un résultat d'erreur plutôt que de
  s'exécuter silencieusement — un script ne peut pas utiliser un type que l'opérateur a coupé.
- Chaque appel `solidping.*` compte dans le même budget de 20 appels que
  `http.*`. Le 21e appel — de l'un ou l'autre genre, en toute combinaison — renvoie un
  résultat d'erreur nommant la limite au lieu de s'exécuter.

## Limites {#limits}

| Limite | Valeur |
|---|---|
| Taille du script | 64 Ko |
| Sous-contrôles (`http.*` + `solidping.*` + chaque `connect`/`open` combinés) | 20 par exécution |
| Pages navigateur | 1 par exécution |
| Actions navigateur (chaque appel `page.*` sauf `url()`/`close()`) | 100 par exécution, comptées **séparément** du budget de 20 appels ci-dessus |
| Sessions RDP | 1 par exécution |
| Actions RDP (chaque appel `session.*` sauf `logoff()`/`disconnect()`/`close()`) | 100 par exécution, comptées **séparément** du budget de 20 appels ci-dessus |
| Connexions (`tcp` + `udp` + `websocket` combinés) | 5 par exécution, comptées au `connect`/`open` **que les précédentes aient été fermées ou non** |
| Actions socket (`write`/`read`/`send`/`receive` ; `close()` est gratuit) | 200 par exécution, comptées **séparément** du budget de 20 appels |
| Sortie console | 16 Ko |
| Corps de réponse HTTP, `page.text()`, `page.evaluate()` | 1 Mo (un plafond partagé) |
| Octets lus sur tous les handles de socket | 1 Mo par exécution — une lecture de socket **dépense** ce budget, et le prochain corps de réponse HTTP est plafonné à ce qui reste |
| Octets par `read` / `receive` | 64 Ko par défaut via `maxBytes`, plafond 1 Mo |
| Octets par `write` / `send` | 64 Ko |
| Entrées `env` / `secrets` | 50 chacune |
| Timeout par défaut / maximum | 30s |
| Pot à cookies (par session) | 100 cookies, 4 Ko chacun |
| Mémoire construite par les appels natifs (voir ci-dessous) | 64 Mo par exécution |
| Mémoire du processus script (voir ci-dessous) | 256 Mo par exécution |

### Exécutions de test {#test-run-limits}

Le bouton **Test** de l'éditeur (`POST /api/v1/orgs/{org}/checks/test-run`) exécute un script non
sauvegardé une fois, sur le nœud API. Pour qu'une organisation ne puisse pas s'approprier ce nœud,
les exécutions de test ont leurs propres limites fixes, en plus de celles ci-dessus :

| Limite | Valeur |
|---|---|
| Exécutions de test en vol | 1 par organisation, 4 par nœud API |
| Exécutions de test démarrées | 20 par minute par organisation |
| Créneaux navigateur | les exécutions de test détiennent au plus 2 des 4 du nœud, les 2 autres restent pour les contrôles navigateur planifiés |

Une exécution au-delà d'une de ces limites est refusée aussitôt avec `429 RATE_LIMITED` et un
en-tête `Retry-After`
(5 secondes pour les limites en vol, 60 pour celle par minute). Une exécution de test qui ouvre un
navigateur alors que 2 exécutions de test en détiennent déjà un attend un créneau dans son propre
timeout.

### Budget mémoire {#memory-budget}

Le script s'exécute dans le worker de contrôles, que chaque organisation partage, et
le timeout ne peut pas arrêter un seul appel natif : `"x".repeat(1e9)` allouerait la chaîne
entière avant même que l'échéance soit regardée. Donc les builtins qui construisent une grande
valeur en un appel puisent dans un budget de 64 Mo par exécution, **avant** d'allouer :

- `String.prototype.repeat`, `padStart`, `padEnd` (la longueur du résultat) ;
- `Array.prototype.join` et le `join` des typed arrays (la longueur du résultat) ;
- `Array(n)` / `new Array(n)`, `Array.prototype.fill` et `Array.from` (16
  octets par emplacement) ;
- `Array.prototype.map`, `toSorted`, `toReversed`, `toSpliced` et `with` (16
  octets par emplacement du résultat, dimensionné d'après `length` : poser `a.length = 4e9`
  est gratuit, le copier ne l'est pas) ; `Array.prototype.sort` trie en place, il n'est donc
  refusé que lorsque sa copie de travail (16 octets par emplacement de `length`) ne tiendrait pas
  dans ce qui reste ;
- `Array.prototype.concat`, `slice`, `splice`, `filter`, `flat` et `flatMap`
  (16 octets par emplacement du résultat : sur un tableau dense, `a = a.concat(a)`
  double la mémoire à chaque appel) ;
- `String.prototype.split` (16 octets par partie : `s.split("")` fait un emplacement par
  caractère), `replace` et `replaceAll` (la sortie : l'entrée plus chaque remplacement développé,
  `$&`, `` $` ``, `$'`, `$1` ou le résultat d'une fonction de remplacement), et `match` avec une
  regexp globale (32 octets par correspondance, au fur et à mesure où chacune est trouvée) ; il en
  va de même pour les méthodes `RegExp.prototype` dont ils dépendent,
  appelées directement (`re[Symbol.split](s)`, `re[Symbol.replace](s, "$'")`,
  `re[Symbol.match](s)`) ;
- `Function.prototype.apply`, `Reflect.apply` et `Reflect.construct` avec une liste d'arguments de
  type array-like (16 octets par argument) ;
- `new ArrayBuffer(n)` et les constructeurs de typed arrays (`new Uint8Array(n)`,
  une copie d'un tableau, d'un array-like ou d'un typed array, `Uint8Array.from`, …),
  mais pas une vue sur un tampon existant ;
- `JSON.stringify` (la sortie telle qu'elle est écrite : chaque clé, valeur et
  retrait, donc un tableau d'un million de références à une même chaîne est refusé en cours de
  route), `Array.prototype.toLocaleString` et celle des typed arrays (comme
  `join`), `String.prototype.normalize`, `String.raw`, `encodeURI`,
  `encodeURIComponent` et `escape` (la sortie).

Un `length` est lu une fois : un array-like dont le getter `length` répond 0 à la charge ne peut
pas répondre `4e9` à la copie.

Une chaîne construite avec `+` est stockée comme ses deux moitiés jusqu'à ce que quelque chose ait
besoin de ses caractères, donc doubler une chaîne 30 fois ne coûte rien jusque-là. Au-delà de
64 Ko, cette première lecture est aussi facturée (un octet par caractère) lorsqu'elle a lieu dans
une méthode `String.prototype` ou `RegExp`, dans `JSON.parse`, `JSON.stringify`,
`parseInt`, `parseFloat`, les fonctions `decode*`/`encode*`, `escape`,
`unescape`, `RegExp(s)`, `String(s)` et `Number(s)`, dans une liaison quelconque
(`console.*`, `http.*`, `solidping.*`, `base64.*`, …, chaînes imbriquées dans leurs arguments
comprises), dans le résultat renvoyé, ou dans une exception non attrapée (une chaîne levée, ou le
message d'un `Error`). Un argument de liaison ou un résultat imbriqué à plus de 64 niveaux de
profondeur, ou contenant plus d'un million de valeurs, est refusé plutôt que laissé non vérifié.
Une lecture en dehors de ces appels (`s[0]`, `s == t`,
`+s`, un template literal) n'est pas facturée, et le timeout ne peut pas l'arrêter
non plus : la copie se fait en un appel natif, qui va à son terme. C'est la limite mémoire du
processus script (ci-dessous) qui arrête celles-ci.

Le texte d'erreur d'un contrôle qui se termine sur une exception non attrapée est coupé à 16 Ko.

Une chaîne compte un octet par caractère. Le budget s'accumule entre les appels, donc une boucle
d'allocations moyennes est refusée une fois que leur somme dépasse 64 Mo. Un appel refusé n'alloue
rien et lève un `RangeError` dont le message commence par
`memory budget exceeded` ; non attrapée, le contrôle rapporte `error`. Les
scripts ordinaires restent bien en deçà.

### Isolation de processus {#process-isolation}

Chaque exécution exécute le script dans un processus qui lui est propre, un enfant du worker de
contrôles (ou de l'API, pour les outils de rédaction par IA). L'enfant a une limite mémoire dure de
256 Mo et est tué au timeout du contrôle si un appel natif l'empêche de revenir. Les liaisons
(`http`, `solidping.*`, `browser`,
`rdp`, `vnc`, `tcp`, `udp`, `websocket`) continuent de tourner dans le worker, donc les
règles d'egress, les listes blanches d'hôtes et les limites ci-dessus s'y appliquent inchangées.

- Un script qui dépasse la limite mémoire se termine en `error`, avec
  `memory limit exceeded` dans son texte d'erreur. Le worker et les autres contrôles
  continuent.
- Un script tué à son timeout se termine en `timeout`.
- Dans les deux cas la sortie console est perdue : elle vivait dans le processus tué.
- Le worker borne ce qu'il construit à partir des valeurs que le processus script renvoie. Les
  arguments d'un appel de liaison sont limités à 8 Mo, le résultat du script à 4 Mo, et chacun à
  131 072 valeurs JSON. Au-delà de l'une de ces limites l'exécution se termine en `error`,
  en nommant la limite, et le worker ne construit rien à partir du message. Les arguments
  sont toujours sérialisés avec le `JSON.stringify` d'origine, même si le script l'a remplacé.

Les opérateurs auto-hébergés peuvent ajuster cela avec des variables d'environnement :

| Variable | Défaut | Effet |
|---|---|---|
| `SP_JS_ISOLATION` | on | `off` exécute les scripts dans le processus du worker, comme avant |
| `SP_JS_MEMORY_LIMIT_MB` | `256` | Limite mémoire du processus script (minimum 32) |
| `SP_JS_CGROUP` | unset | Linux : un répertoire cgroup v2 délégué. Chaque processus script reçoit un sous-cgroup de celui-ci avec `memory.max` défini |

Sous Linux, la limite est aussi appliquée comme limite d'espace d'adressage (`RLIMIT_AS`),
mesurée d'après ce que le runtime Go avait déjà mappé quand le script a démarré.

Les expressions régulières tournent sur un moteur à retour arrière, et le timeout ne peut pas en
arrêter une au milieu d'une correspondance. Chaque correspondance est limitée à **2 secondes** :
au-delà, l'appel lève un `RangeError` et, non attrapée, le contrôle rapporte `error` avec
`regular expression took too long`. Un motif à quantificateurs imbriqués tel que
`/^(?=a)(a+)+$/` contre une longue entrée qui ne correspond pas l'atteint.

Un appel qui correspond de nombreuses fois (un `replace`, `replaceAll`, `match` ou
`matchAll` global, et chaque `split`) est borné par le **timeout** du contrôle dans son
ensemble : avant chaque correspondance il vérifie l'échéance de l'exécution, et une fois l'échéance
passée la correspondance suivante lève au lieu de démarrer, pour que le contrôle rapporte
`timeout`. Une exécution dépasse son timeout d'une correspondance au plus (2 secondes).

Chaque budget est dépensé **avant** que l'appel ne s'exécute, pour qu'un appel refusé coûte quand
même son unité et qu'un script ne puisse pas faire tourner gratuitement le chemin du refus. Les
connexions partagent le budget de 20 appels plutôt que de recevoir un pool qui leur serait propre,
parce que `http.*` a posé cette règle et qu'un seul nombre est plus facile à garder en tête : un
script qui dépense 18 appels en HTTP a deux connexions restantes. C'est le compromis voulu.

## Exemples complets {#full-examples}

Chaque exemple ci-dessous est copiable-collable et se termine par un `return`. Ceux marqués
« (tested) » sont exécutés par
[`docs_examples_test.go`](https://github.com/solidping/solidping/blob/main/server/internal/checkers/checkjs/docs_examples_test.go)
contre un véritable fixture `httptest` à chaque build — le commentaire juste avant le bloc est ce
qui indique au test quel fixture et quelle assertion exécuter.

### Santé d'une API JSON (tested) {#json-api-health-tested}

<!-- test: json-health -->
```js
var resp = http.get(env.BASE_URL + "/health");
if (resp.error) {
  return { status: "error", output: { error: resp.error } };
}
var data = JSON.parse(resp.body);
if (resp.statusCode !== 200 || data.status !== "ok") {
  return { status: "down", output: { statusCode: resp.statusCode, body: resp.body } };
}
return { status: "up", metrics: { latencyMs: data.latencyMs } };
```

### Connexion par bearer token, puis un appel authentifié (tested) {#bearer-token-login-then-an-authenticated-call-tested}

L'exemple de chaînage : se connecter avec un `POST` JSON, extraire le token de la
réponse, puis l'envoyer sur l'appel suivant. Le mot de passe vient de `secrets`,
l'URL de base et le nom d'utilisateur de `env` — jamais l'inverse.

<!-- test: bearer-chain -->
```js
var login = http.post(env.BASE_URL + "/login", {
  headers: { "Content-Type": "application/json" },
  body: JSON.stringify({ username: env.USERNAME, password: secrets.PASSWORD }),
});
if (login.error || login.statusCode !== 200) {
  return { status: "down", output: { step: "login", statusCode: login.statusCode, error: login.error } };
}
var token = JSON.parse(login.body).token;
var me = http.get(env.BASE_URL + "/me", {
  headers: { "Authorization": "Bearer " + token },
});
return { status: me.statusCode === 200 ? "up" : "down", output: { step: "me", statusCode: me.statusCode } };
```

Un test avec le mauvais mot de passe prouve que cet exemple vérifie réellement l'identifiant : il
renvoie `"down"`, pas `"up"` — l'étape du token ne voit jamais de token valide à chaîner.

### Connexion par formulaire avec une session (tested) {#form-login-with-a-session-tested}

L'exemple du pot à cookies : récupérer la page de connexion (qui pose un cookie CSRF), poster le
formulaire avec `followRedirects: false` pour que le `302` lui-même soit observable, et affirmer
directement dessus.

<!-- test: form-session -->
```js
var s = http.session();
s.get(env.BASE_URL + "/form/login"); // captures the csrf cookie
var login = s.post(env.BASE_URL + "/form/login", {
  headers: { "Content-Type": "application/x-www-form-urlencoded" },
  body: "username=" + env.USERNAME + "&password=" + encodeURIComponent(secrets.PASSWORD),
  followRedirects: false,
});
return {
  status: login.statusCode === 302 && login.headers.Location === "/dashboard" ? "up" : "down",
  output: { statusCode: login.statusCode },
};
```

**La variante manuelle, sans pot** — lire `Set-Cookie` sur la première
réponse et le renvoyer à la main sur la seconde. Elle atteint le même résultat
ici, mais a une vraie réserve : un cookie posé *pendant* une chaîne de redirections (un saut dont
la version manuelle ne voit jamais les en-têtes) est perdu de cette manière. Préférez
`http.session()` chaque fois que la page de connexion elle-même redirige.

<!-- test: form-manual-cookie -->
```js
var page = http.get(env.BASE_URL + "/form/login");
var cookie = page.headers["Set-Cookie"];
var login = http.post(env.BASE_URL + "/form/login", {
  headers: {
    "Content-Type": "application/x-www-form-urlencoded",
    "Cookie": cookie.split(";")[0],
  },
  body: "username=" + env.USERNAME + "&password=" + encodeURIComponent(secrets.PASSWORD),
  followRedirects: false,
});
return { status: login.statusCode === 302 ? "up" : "down" };
```

### Basic auth via en-tête (tested) {#basic-auth-via-header-tested}

`base64.encode` construit l'en-tête à la main — utile quand il faut ajouter ou calculer d'autres
en-têtes à côté. Pour le cas courant de « envoyer simplement Basic auth sur ce seul appel »,
`solidping.http({ url, basicAuth: "user:pass" })` est plus simple : l'identifiant est stocké
chiffré de la même manière que le champ Basic Auth propre d'un contrôle `http`, et vous n'avez pas
à penser à l'encodage du tout.

<!-- test: basic-auth -->
```js
var creds = base64.encode(env.USERNAME + ":" + secrets.PASSWORD);
var resp = http.get(env.BASE_URL + "/basic", {
  headers: { "Authorization": "Basic " + creds },
});
return { status: resp.statusCode === 200 ? "up" : "down" };
```

### Flux multi-étapes avec nettoyage (tested) {#multi-step-workflow-with-cleanup-tested}

Créer une ressource, la relire, et toujours tenter la suppression — même si la lecture a échoué —
pour qu'un contrôle qui échoue ne laisse pas de débris sur la cible.

<!-- test: create-read-delete -->
```js
var steps = [];
var created = http.post(env.BASE_URL + "/items", {
  headers: { "Content-Type": "application/json" },
  body: JSON.stringify({ name: "probe" }),
});
steps.push("create");
if (created.statusCode !== 201) {
  return { status: "down", output: { step: "create", statusCode: created.statusCode, steps: steps } };
}
var id = JSON.parse(created.body).id;
var status = "up";
var error;
var readBack = http.get(env.BASE_URL + "/items/" + id);
steps.push("read");
if (readBack.statusCode !== 200) {
  status = "down";
  error = "unexpected read status " + readBack.statusCode;
}
// Cleanup is always attempted, whether or not the read above succeeded.
http.delete(env.BASE_URL + "/items/" + id);
steps.push("delete");
return { status: status, output: { steps: steps, error: error } };
```

### Agrégation de sous-contrôles (tested) {#aggregating-sub-checks-tested}

Replier plusieurs appels `solidping.*` en un seul résultat : le pire statut gagne, et
la durée propre de chaque appel est rapportée comme métrique.

<!-- test: aggregate-subchecks -->
```js
var checks = [
  solidping.http({ url: env.BASE_URL + "/agg/ok" }),
  solidping.http({ url: env.BASE_URL + "/agg/ok" }),
  solidping.http({ url: env.BASE_URL + "/agg/bad" }),
];
var worst = "up";
var metrics = {};
checks.forEach(function (result, index) {
  metrics["check" + index + "Duration"] = result.duration;
  if (result.status !== "up") {
    worst = "down";
  }
});
return { status: worst, metrics: metrics };
```

### Basic auth via un vrai navigateur (tested) {#basic-auth-through-a-real-browser-tested}

Une page derrière une authentification HTTP Basic, avec les identifiants dans `secrets`.

<!-- test: browser-basic-auth -->
```js
var page = browser.open();
page.basicAuth(secrets.USER, secrets.PASSWORD);
var nav = page.goto(env.BASE_URL + "/");
if (!nav.ok) return { status: "down", output: { error: nav.error } };
var heading = page.text("h1");
if (!heading.ok || heading.text !== "welcome") {
  return { status: "down", output: { heading: heading.text, error: heading.error } };
}
return { status: "up", metrics: { loadMs: nav.duration } };
```

### Connexion par formulaire via un vrai navigateur (tested) {#form-login-through-a-real-browser-tested}

Le flux qu'un contrôle de chargement de page ne peut pas exprimer : remplir le vrai formulaire,
attendre que l'application fasse son rendu, puis remettre la session du navigateur à un appel HTTP
simple. Nécessite un worker avec navigateur — voir [`browser`](#browser) — et tourne au plancher de
1m.

<!-- test: browser-login -->
```js
var page = browser.open();
var nav = page.goto(env.BASE_URL + "/login");
if (!nav.ok) return { status: "down", output: { step: "load", error: nav.error } };
page.fill("#email", env.USERNAME);
page.fill("#password", secrets.PASSWORD);
page.click("button[type=submit]");
var dash = page.waitFor("[data-testid=dashboard]", { timeout: "10s" });
if (!dash.ok) {
  page.screenshot();
  return { status: "down", output: { step: "login", url: page.url(), error: dash.error } };
}
// Hand the browser's session to a plain HTTP call: cookies go on the header,
// http.session()'s jar is filled by the target only.
var cookie = page.cookies().map(function (c) { return c.name + "=" + c.value; }).join("; ");
var me = http.get(env.BASE_URL + "/api/me", { headers: { Cookie: cookie } });
if (me.error || me.statusCode !== 200) {
  return { status: "down", output: { step: "api", statusCode: me.statusCode, error: me.error } };
}
return { status: "up", metrics: { loginMs: nav.duration + dash.duration } };
```

La capture d'écran sur la branche d'échec n'est conservée que parce que cette branche renvoie
`down` ; le même appel sur le chemin de succès serait écarté. Cet exemple est aussi livré comme
l'échantillon **JS: Browser Form Login** dans le sélecteur d'échantillons du tableau de bord, à
partir de la même source, pour que les deux ne puissent pas diverger. Le choisir ajoute une ligne
`PASSWORD` vide à l'éditeur **Secrets**, à remplir avant de sauvegarder.

### Redis : AUTH, puis PING (tested) {#redis-auth-then-ping-tested}

La conversation qu'un contrôle `tcp` ne peut pas tenir : le second message n'a de sens que si le
premier a réussi, et la réponse au premier doit être *lue* pour le savoir. `env.REDIS_ADDR` est
`host:port` ; le mot de passe vient de `secrets`.

<!-- test: tcp-redis-ping -->
```js
var c = tcp.connect(env.REDIS_ADDR, { timeout: "3s" });
if (!c.ok) {
  return { status: "down", output: { step: "connect", error: c.error, class: c.class } };
}
c.write("AUTH " + secrets.REDIS_PASSWORD + "\r\n");
var auth = c.read({ until: "\r\n", timeout: "2s" });
if (auth.data.charAt(0) !== "+") {
  c.close();
  return { status: "down", output: { step: "auth", reply: auth.data } };
}
c.write("PING\r\n");
var pong = c.read({ until: "\r\n", timeout: "2s" });
c.close();
return {
  status: pong.data === "+PONG\r\n" ? "up" : "down",
  metrics: { connectMs: c.connectDuration, pingMs: pong.duration },
  output: { reply: pong.data },
};
```

Un test avec le mauvais mot de passe prouve que cet exemple vérifie réellement l'identifiant : RESP
répond `-ERR …`, le test du `+` échoue, et le contrôle rapporte
`down` à l'étape `auth` au lieu de filer vers `PING`. Cet exemple est aussi
livré comme l'échantillon **JS: Redis AUTH + PING** dans le sélecteur d'échantillons du tableau de
bord, à partir de la même source, pour que les deux ne puissent pas diverger. Le choisir ajoute une
ligne `REDIS_PASSWORD` vide à l'éditeur **Secrets**, à remplir avant de sauvegarder.

### Une requête UDP binaire (tested) {#a-binary-udp-query-tested}

Des octets en entrée et en sortie en hexadécimal, car une chaîne JS ne peut pas les porter. Un
datagramme par appel — il n'y a pas de `until` sur l'UDP.

<!-- test: udp-query -->
```js
var u = udp.open(env.UDP_ADDR, { timeout: "2s" });
if (!u.ok) {
  return { status: "down", output: { step: "open", error: u.error } };
}
u.send("5350 0100 0001", { encoding: "hex" });
var reply = u.receive({ timeout: "2s", encoding: "hex" });
u.close();
if (!reply.ok) {
  return { status: "down", output: { step: "receive", error: reply.error, timedOut: reply.timedOut } };
}
return {
  status: reply.data.indexOf("5350") === 0 ? "up" : "down",
  metrics: { replyBytes: reply.bytes, replyMs: reply.duration },
  output: { reply: reply.data },
};
```

### Un flux WebSocket : s'abonner, puis attendre l'événement qui compte (tested) {#a-websocket-feed-subscribe-then-wait-for-the-event-that-matters-tested}

Les trames avant celle qui vous importent sont le problème du script à sauter, et c'est exactement
pourquoi un handle vaut mieux qu'un contrôle à usage unique ici : un contrôle `websocket`
appariant un motif se déclencherait sur la première trame qui se trouve le contenir.

<!-- test: websocket-subscribe -->
```js
var ws = websocket.connect(env.FEED_URL, { timeout: "5s" });
if (!ws.ok) {
  return { status: "down", output: { step: "handshake", error: ws.error, statusCode: ws.statusCode } };
}
ws.send(JSON.stringify({ op: "subscribe", channel: "heartbeat" }));
for (var i = 0; i < 5; i++) {
  var frame = ws.receive({ timeout: "5s" });
  if (!frame.ok) {
    ws.close();
    return { status: "down", output: { step: "receive", error: frame.error, skipped: i } };
  }
  var event = JSON.parse(frame.data);
  if (event.type === "heartbeat") {
    ws.close({ code: 1000 });
    return { status: "up", metrics: { seq: event.seq, waitMs: frame.duration }, output: { skipped: i } };
  }
}
ws.close();
return { status: "down", output: { step: "subscribe", error: "no heartbeat frame in 5 frames" } };
```

### Contrôle conditionné au temps {#time-conditional-check}

Sautez la sonde en dehors des heures ouvrées sans rien appeler — notez que le contrôle continue
cependant de **s'exécuter** sur sa période normale ; ceci décide seulement si cette exécution fait
quelque chose.

```js
var hour = new Date().getUTCHours();
if (hour < 6 || hour >= 22) {
  return { status: "up", output: { skipped: "outside business hours" } };
}
var resp = http.get(env.BASE_URL + "/health");
return { status: resp.statusCode === 200 ? "up" : "down" };
```

Cet exemple est compilé par le même test que tous les autres de cette page, mais
n'est pas exécuté contre un fixture : sa branche dépend de l'horloge, pas
de quelque chose qu'un serveur `httptest` peut contrôler.

### Config-as-code {#config-as-code}

L'exemple bearer-token ci-dessus, sous forme d'un document
[config-as-code](./config-as-code.md) suivi — l'identifiant est une référence
`${param:}`, donc rien de sensible n'est dans git :

```yaml
type: js
name: Login smoke test
period: 5m
config:
  tunnelCheckUid: 8f2c1a6e-3b4d-4e5f-9a1b-2c3d4e5f6a7b # the bastion's ssh check uid; omit if reachable directly
  script: |
    var login = http.post(env.BASE_URL + "/login", {
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ username: env.USERNAME, password: secrets.PASSWORD }),
    });
    if (login.error || login.statusCode !== 200) {
      return { status: "down", output: { step: "login" } };
    }
    var token = JSON.parse(login.body).token;
    var me = http.get(env.BASE_URL + "/me", {
      headers: { "Authorization": "Bearer " + token },
    });
    return { status: me.statusCode === 200 ? "up" : "down" };
  env:
    BASE_URL: https://api.acme.com
    USERNAME: probe
  secrets:
    PASSWORD: "${param:acme-probe-password}"
```

## Dépannage {#troubleshooting}

**`script must return a result object`** — le script n'a rien `return`é (ou a retourné
`null`/`undefined`). Tout script doit se terminer par un
`return { status: ... }`, y compris chaque branche de sortie anticipée.

**`sub-check limit of 20 exceeded`** — le script a appelé `http.*` et
`solidping.*` plus de 20 fois combinées en une exécution. Le 21e appel
renvoie cette erreur au lieu de s'exécuter ; cherchez une boucle non bornée qui appelle l'un ou
l'autre.

**Statut `timeout` sans raison évidente** — le script n'a pas retourné avant que le `timeout` du
contrôle se soit écoulé. Un appel `sleep(ms)` trop long, un appel `http.*` lent à répondre sans
option `timeout` propre, ou un script bloqué dans une boucle sont les causes habituelles ; notez
que c'est le moteur qui rapporte le script, pas le script qui se rapporte lui-même — voir
[Contrat de résultat](#result-contract).

**`env.X` (ou `secrets.X`) est `undefined`** — le nom n'est pas sur le contrôle :
soit il n'a jamais été ajouté (vérifiez les éditeurs `env`/`secrets` du tableau de bord, ou
la valeur API/`sp`/config-as-code, pour une faute de frappe), soit — pour `secrets` — l'éditeur a
été laissé intact à la sauvegarde et rien n'a jamais été saisi pour cette clé en premier lieu.
Souvenez-vous qu'une valeur `secrets` sauvegardée ne s'affiche plus jamais, donc « est-elle
réellement définie ? » se répond par l'existence de la ligne avec l'espace réservé
« encrypted », pas par sa valeur.

**`check type "browser" is disabled on this server`** — un opérateur a coupé le type de contrôle
`browser` (`checkers.enabled` / `checkers.disabled`), et un script ne le récupère pas. Le même
message apparaît pour
`solidping.check("browser", …)`.

**`docker checks are not available on this deployment`** — un script a appelé
`solidping.check("docker", …)` sur un worker partagé hébergé (SaaS). Un sous-contrôle docker obéit
à la même règle qu'un contrôle docker de premier niveau : exécutez-le depuis une localisation
privée (un agent). Partout, la config d'un sous-contrôle docker est validée comme celle d'un
contrôle de premier niveau, et sous une politique d'egress contraignante son hôte `tcp://` est
établi à travers la politique (un socket `unix://` est refusé).

**`Chrome/Chromium not found` / `cannot reach the remote Chrome (CDP)
endpoint`** — ce worker n'a pas de navigateur. Le contrôle rapporte `error`, jamais
`down` : votre cible n'a jamais été contactée. Donnez à la région un sidecar headless-shell
(`SP_CHECKERS_BROWSER_CDP_URL`) ou épinglez le contrôle à une région dont la liste de capacités
montre `browser` — les contrôles `js` ne sont pas routés automatiquement vers des régions
capables de navigateur.

**`a page is already open`** — un script peut ouvrir **une** page par exécution,
et la fermer ne rachète pas une autre. Pilotez la page que vous avez, ou découpez le flux entre
deux contrôles.

**`browser action limit of 100 exceeded`** — le 101e appel `page.*` renvoie ceci au lieu de
s'exécuter. C'est un budget séparé de celui des 20 appels
`http.*`/`solidping.*` ; une boucle sur une longue liste de sélecteurs en est la cause
habituelle.

**`period for js checks must be at least 60s: scripts that open a browser have
the browser check's 1m floor`** — le script contient `browser.open(`, il hérite donc du
[plancher `browser`](#browser). Montez la période à `1m`, ou cessez d'ouvrir un navigateur.

**`timed out waiting for a free browser slot`** — au plus quatre exécutions de navigateur tournent
à la fois par worker, et un script détient son créneau de `open()` à `close()`. Espacez les
contrôles utilisant le navigateur, ou ajoutez des workers.

**Où est passé mon `console.log` ?** — chaque appel `console.log/warn/error/info`
atterrit dans `output.console` sur le résultat, que le `return` propre du script
comporte ou non un champ `output`.
