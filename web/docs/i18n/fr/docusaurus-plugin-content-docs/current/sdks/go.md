---
sidebar_position: 4
slug: /go
title: Go
---

# Go

Le client Go, paquet [`client`](https://github.com/solidping/solidping/tree/main/server/pkg/client)
du module du serveur SolidPing, est celui qu'utilise la [CLI](/cli). Ses types et
méthodes sont générés depuis la [spécification OpenAPI](/api), si bien qu'il couvre l'API
REST, avec quelques aides écrites à la main pour la connexion, les tokens, les heartbeats et
la configuration en code.

## Installation {#install}

```bash
go get github.com/fclairamb/solidping/server/pkg/client@main
```

Il vit dans le dépôt du serveur et n'a pas de tags de release propres, si bien que Go
enregistre une pseudo-version du commit (`v0.0.0-<date>-<commit>`). Épinglez un commit
spécifique avec `@<commit>` plutôt qu'avec `@main`. Il a besoin de la version de Go du
`go.mod` du serveur (la commande `go` la télécharge quand le réglage `toolchain` le
permet), et seuls les paquets qu'il importe sont compilés dans votre programme.

## Démarrage rapide {#quickstart}

Créez un token d'accès personnel dans SolidPing et exportez-le :

```bash
export SOLIDPING_URL=https://solidping.io
export SOLIDPING_ORG=acme
export SOLIDPING_TOKEN=pat_...
```

```go
package main

import (
	"context"
	"fmt"
	"log"
	"os"

	"github.com/fclairamb/solidping/server/pkg/client"
)

func main() {
	ctx := context.Background()
	org := os.Getenv("SOLIDPING_ORG")

	sp, err := client.New(client.Config{
		BaseURL: os.Getenv("SOLIDPING_URL"),
		Token:   os.Getenv("SOLIDPING_TOKEN"),
	})
	if err != nil {
		log.Fatal(err)
	}

	// Create a check
	name := "Website"
	created, err := sp.CreateCheckWithResponse(ctx, org, client.CreateCheckRequest{
		Name:   &name,
		Config: map[string]any{"url": "https://acme.com"},
	})
	if err != nil {
		log.Fatal(err)
	}
	if created.JSON201 == nil {
		log.Fatalf("create check: %d %s", created.StatusCode(), created.Body)
	}
	fmt.Println(*created.JSON201.Slug, *created.JSON201.Status)

	// List the checks that are down
	down := "down"
	checks, err := sp.ListChecksWithResponse(ctx, org, &client.ListChecksParams{Status: &down})
	if err != nil {
		log.Fatal(err)
	}
	if checks.JSON200 == nil {
		log.Fatalf("list checks: %d %s", checks.StatusCode(), checks.Body)
	}
	for _, check := range *checks.JSON200.Data {
		fmt.Println(*check.Name)
	}

	// Acknowledge every open incident
	active := "active"
	incidents, err := sp.ListIncidentsWithResponse(ctx, org, &client.ListIncidentsParams{State: &active})
	if err != nil {
		log.Fatal(err)
	}
	if incidents.JSON200 == nil {
		log.Fatalf("list incidents: %d %s", incidents.StatusCode(), incidents.Body)
	}
	for _, incident := range *incidents.JSON200.Data {
		_, err := sp.AcknowledgeIncidentWithResponse(ctx, org, *incident.Uid, client.IncidentAckRequest{})
		if err != nil {
			log.Fatal(err)
		}
	}
}
```

## Configuration {#configuration}

`client.New` prend un `client.Config` :

| Champ     | Signification                                                            |
|-----------|-------------------------------------------------------------------------|
| `BaseURL` | Le serveur, comme `https://solidping.io` ou `https://solidping.acme.com` |
| `Token`   | Un token d'accès personnel (`pat_...`) ou un access token venant de `Login` |
| `Verbose` | Journalise chaque requête et réponse sur stderr (voir [Débogage](#debugging)) |

Le client ne lit aucune variable d'environnement pour cela : passez-les vous-même. L'organisation
est un argument de chaque méthode, pas un réglage du client. `SetToken(token)` remplace le token
d'un client existant.

## Appeler l'API {#calling-the-api}

Il y a une méthode par opération de l'API, nommée d'après son `operationId` avec un suffixe
`WithResponse` : `ListChecksWithResponse`, `GetCheckWithResponse`, `UpdateCheckWithResponse`,
`RunCheckNowWithResponse`, `ListIncidentsWithResponse`, `ListStatusPagesWithResponse`,
`ListRegionsWithResponse` et ainsi de suite. La [référence de l'API](/api) les liste toutes.
Chacune prend un `context.Context`, puis les paramètres de chemin (l'organisation en premier),
puis les paramètres de requête sous forme de struct `*...Params` (ou `nil`) et le corps de la
requête sous forme de struct aux noms de champs de l'API.

Les champs facultatifs sont des pointeurs, comme dans la spécification OpenAPI, si bien qu'une
valeur a besoin d'une variable (`name := "Website"; ...Name: &name`). Chaque méthode possède
aussi une variante `...WithBodyWithResponse` qui envoie un `io.Reader` que vous encodez
vous-même.

Le résultat porte le corps décodé du statut auquel le serveur a répondu dans un champ par
statut : `JSON200` (ou `JSON201`) en cas de succès, `JSON400`, `JSON404` et ainsi de suite
pour les erreurs déclarées par la spécification. Il possède aussi `StatusCode()`, le `Body`
brut et le `HTTPResponse`.

### Pagination {#pagination}

Une liste paginée renvoie une `Pagination.Cursor`. Repassez-la comme `Cursor` pour obtenir la
page suivante :

```go
params := &client.ListIncidentsParams{}
for {
	page, err := sp.ListIncidentsWithResponse(ctx, org, params)
	if err != nil {
		log.Fatal(err)
	}
	if page.JSON200 == nil {
		log.Fatalf("list incidents: %d %s", page.StatusCode(), page.Body)
	}
	for _, incident := range *page.JSON200.Data {
		fmt.Println(*incident.Number, *incident.Title)
	}
	p := page.JSON200.Pagination
	if p == nil || p.Cursor == nil || len(*page.JSON200.Data) == 0 {
		break
	}
	params.Cursor = p.Cursor
}
```

## Aides {#helpers}

Quelques méthodes écrites à la main renvoient une valeur simple et une `error` :

- `Login(ctx, org, email, password)`, `Refresh`, `Logout`, `SwitchOrg` et `Me`. Un
  `Login`, `Refresh` ou `SwitchOrg` réussi stocke le nouvel access token dans le client.
- `CreateToken(ctx, org, name, expiresAt)`, `GetTokens` et `RevokeToken` gèrent les tokens
  d'accès personnels.
- `SendHeartbeat(ctx, org, identifier, client.HeartbeatOptions{Token, Status, Message})` pinge
  un [contrôle heartbeat](/features/check-types#heartbeat).
- `ExportAll`, `ExportChecks`, `ValidateChecks`, `ImportChecks`, `ApplyChecks` et
  `ConvertChecks` pilotent la [configuration en code](/features/config-as-code), comme le font
  les commandes import et apply de la CLI.
- `ListCheckDependencies`, `AddCheckDependency` et `DeleteCheckDependency` gèrent les
  [dépendances de contrôles](/features/check-dependencies).

```go
sp, err := client.New(client.Config{BaseURL: "https://solidping.acme.com"})
if err != nil {
	log.Fatal(err)
}
if _, err := sp.Login(ctx, "acme", "alice@acme.com", password); err != nil {
	log.Fatal(err)
}
token, err := sp.CreateToken(ctx, "acme", "ci", nil)
if err != nil {
	log.Fatal(err)
}
fmt.Println(*token.Token) // pat_..., shown only once
```

## Erreurs {#errors}

```go
resp, err := sp.GetCheckWithResponse(ctx, org, "missing", nil)
switch {
case errors.Is(err, client.ErrPasswordChangeRequired):
	log.Fatal("this account must set a new password first")
case err != nil:
	log.Fatal(err) // the server could not be reached
case resp.JSON404 != nil:
	fmt.Println("no such check:", resp.JSON404.Title)
case resp.JSON200 == nil:
	log.Fatalf("unexpected status %d: %s", resp.StatusCode(), resp.Body)
default:
	fmt.Println(*resp.JSON200.Name)
}
```

Une méthode générée renvoie une `error` seulement quand la requête n'a pas pu être faite ou
que le serveur n'a pas pu être atteint. Un statut d'erreur HTTP n'est pas une `error` :
vérifiez le champ `JSON...` du statut, ou `StatusCode()`. Un corps d'erreur possède le
`title`, le `code` et le `detail` de l'API.

Les aides transforment un statut d'erreur en une `error` qui enveloppe
`client.ErrUnexpectedStatus` (ou `ErrAuthenticationFailed`, `ErrUnauthorized`,
`ErrTokenNotFound`), avec le `title` du serveur dans le message. Chaque appel renvoie
`client.ErrPasswordChangeRequired` quand le compte doit changer son mot de passe avant
d'utiliser l'API.

## Réessais et timeout {#retries-and-timeout}

Le client ne réessaie pas et ne définit aucun timeout : donnez à chaque appel un `context`
avec une échéance (`context.WithTimeout`) et réessayez là où votre programme en a besoin. Un
`POST` n'est pas sûr à réessayer aveuglément, car l'API n'a pas de clé d'idempotence.

## Débogage {#debugging}

`Config.Verbose: true`, ou `SP_LOG_HTTP_CALLS=1` dans l'environnement, affiche chaque requête
et réponse sur stderr, en-têtes et corps compris. Cela inclut l'en-tête `Authorization`, donc
ne conservez pas ces journaux.
