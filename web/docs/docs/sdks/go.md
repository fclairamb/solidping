---
sidebar_position: 4
slug: /go
title: Go
---

# Go

The Go client, package [`client`](https://github.com/fclairamb/solidping/tree/main/server/pkg/client)
of the SolidPing server module, is the one the [CLI](/docs/cli) uses. Its types and
methods are generated from the [OpenAPI spec](/docs/api), so it covers the REST API, with a few
hand-written helpers for login, tokens, heartbeats and config-as-code.

## Install

```bash
go get github.com/fclairamb/solidping/server/pkg/client@main
```

It lives in the server repository and has no release tags of its own, so Go records a
pseudo-version of the commit (`v0.0.0-<date>-<commit>`). Pin a specific commit with
`@<commit>` instead of `@main`. It needs the Go version of the server's `go.mod` (the `go`
command downloads it when the `toolchain` setting allows), and only the packages it imports are
compiled into your program.

## Quickstart

Create a personal access token in SolidPing and export it:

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

## Configuration

`client.New` takes a `client.Config`:

| Field     | Meaning                                                                 |
|-----------|-------------------------------------------------------------------------|
| `BaseURL` | The server, such as `https://solidping.io` or `https://solidping.acme.com` |
| `Token`   | A personal access token (`pat_...`) or an access token from `Login`     |
| `Verbose` | Logs every request and response on stderr (see [Debugging](#debugging)) |

The client reads no environment variable for these: pass them yourself. The organization is an
argument of each method, not a setting of the client. `SetToken(token)` replaces the token of an
existing client.

## Calling the API

There is one method per API operation, named after its `operationId` with a `WithResponse`
suffix: `ListChecksWithResponse`, `GetCheckWithResponse`, `UpdateCheckWithResponse`,
`RunCheckNowWithResponse`, `ListIncidentsWithResponse`, `ListStatusPagesWithResponse`,
`ListRegionsWithResponse` and so on. The [API reference](/docs/api) lists them all. Each takes a
`context.Context`, then the path parameters (the organization first), then the query parameters
as a `*...Params` struct (or `nil`) and the request body as a struct of the API field names.

Optional fields are pointers, as in the OpenAPI spec, so a value needs a variable (`name :=
"Website"; ...Name: &name`). Each method also has a `...WithBodyWithResponse` variant that sends
an `io.Reader` you encode yourself.

The result carries the decoded body of the status the server answered in a field per status:
`JSON200` (or `JSON201`) on success, `JSON400`, `JSON404` and so on for the errors the spec
declares. It also has `StatusCode()`, the raw `Body` and the `HTTPResponse`.

### Pagination

A paginated list returns a `Pagination.Cursor`. Pass it back as `Cursor` to get the next page:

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

## Helpers

A few hand-written methods return a plain value and an `error`:

- `Login(ctx, org, email, password)`, `Refresh`, `Logout`, `SwitchOrg` and `Me`. A successful
  `Login`, `Refresh` or `SwitchOrg` stores the new access token in the client.
- `CreateToken(ctx, org, name, expiresAt)`, `GetTokens` and `RevokeToken` manage personal access
  tokens.
- `SendHeartbeat(ctx, org, identifier, client.HeartbeatOptions{Token, Status, Message})` pings a
  [heartbeat check](/docs/features/check-types#heartbeat).
- `ExportAll`, `ExportChecks`, `ValidateChecks`, `ImportChecks`, `ApplyChecks` and
  `ConvertChecks` drive [config-as-code](/docs/features/config-as-code), as the CLI's import and
  apply commands do.
- `ListCheckDependencies`, `AddCheckDependency` and `DeleteCheckDependency` manage
  [check dependencies](/docs/features/check-dependencies).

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

## Errors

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

A generated method returns an `error` only when the request could not be made or the server
could not be reached. An HTTP error status is not an `error`: check the `JSON...` field of the
status, or `StatusCode()`. An error body has the API's `title`, `code` and `detail`.

The helpers turn an error status into an `error` that wraps `client.ErrUnexpectedStatus` (or
`ErrAuthenticationFailed`, `ErrUnauthorized`, `ErrTokenNotFound`), with the server's `title` in
the message. Every call returns `client.ErrPasswordChangeRequired` when the account must change
its password before using the API.

## Retries and timeout

The client does not retry and sets no timeout: give each call a `context` with a deadline
(`context.WithTimeout`) and retry where your program needs it. A `POST` is not safe to retry
blindly, because the API has no idempotency key.

## Debugging

`Config.Verbose: true`, or `SP_LOG_HTTP_CALLS=1` in the environment, prints every request and
response on stderr, headers and bodies included. That includes the `Authorization` header, so do
not keep these logs.
