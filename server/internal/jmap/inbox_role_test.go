package jmap_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/jmap"
)

// newMailboxServer serves session discovery and a Mailbox/get answering the
// given list, nothing else.
func newMailboxServer(t *testing.T, mailboxes string) *httptest.Server {
	t.Helper()

	var srv *httptest.Server

	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/jmap", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"capabilities":{"urn:ietf:params:jmap:core":{},"urn:ietf:params:jmap:mail":{}},` +
			`"accounts":{"acc-1":{"name":"x","isPersonal":true}},` +
			`"primaryAccounts":{"urn:ietf:params:jmap:mail":"acc-1"},` +
			`"apiUrl":"` + srv.URL + `/jmap","state":"s"}`))
	})
	mux.HandleFunc("/jmap", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"methodResponses":[["Mailbox/get",{"list":` + mailboxes +
			`},"c0"]],"sessionState":"s"}`))
	})

	srv = httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	return srv
}

func resolveWith(t *testing.T, mailboxes, mailboxName string) (*jmap.Mailboxes, error) {
	t.Helper()

	srv := newMailboxServer(t, mailboxes)

	cfg := jmap.Config{
		Enabled:       true,
		SessionURL:    srv.URL + "/.well-known/jmap",
		Username:      "u",
		Password:      "p",
		AddressDomain: "ingest.acme.com",
		MailboxName:   mailboxName,
	}
	cfg.ApplyDefaults()

	client := jmap.NewClient(&cfg)
	_, err := client.DiscoverSession(context.Background())
	require.NoError(t, err)

	return jmap.ResolveMailboxesForTest(context.Background(), client, &cfg)
}

// TestResolveInboxFallsBackToRole proves an inbox the server names
// differently (localized, renamed) is still found through its standard
// "inbox" role when the default name is configured.
func TestResolveInboxFallsBackToRole(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	mboxes, err := resolveWith(t, `[
		{"id":"in","name":"Boite de reception","role":"inbox"},
		{"id":"processed","name":"Processed"}
	]`, "")
	r.NoError(err)
	r.Equal("in", mboxes.Inbox.ID)
}

// TestResolveInboxExplicitNameNoFallback proves an explicitly configured
// mailbox name is never swapped for the role inbox.
func TestResolveInboxExplicitNameNoFallback(t *testing.T) {
	t.Parallel()

	_, err := resolveWith(t, `[
		{"id":"in","name":"Inbox","role":"inbox"},
		{"id":"processed","name":"Processed"}
	]`, "Monitoring")
	require.ErrorIs(t, err, jmap.ErrMailboxNotFound)
}
