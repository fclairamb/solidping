package usage_test

import (
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/usage"
)

//nolint:paralleltest // sets the process-wide version
func TestSend(t *testing.T) {
	setVersion(t, "1.2.3")

	var gotBody []byte

	var gotHeaders http.Header

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotBody, _ = io.ReadAll(r.Body)
		gotHeaders = r.Header.Clone()
		w.WriteHeader(http.StatusAccepted)
	}))
	defer srv.Close()

	report := &usage.Report{SchemaVersion: usage.SchemaVersion, Date: time.Now().UTC()}
	require.NoError(t, usage.Send(t.Context(), usage.NewClient(), srv.URL, report))

	require.Equal(t, "application/json", gotHeaders.Get("Content-Type"))
	require.Equal(t, "solidping.io/1.2.3", gotHeaders.Get("User-Agent"))

	var decoded usage.Report
	require.NoError(t, json.Unmarshal(gotBody, &decoded))
	require.Equal(t, usage.SchemaVersion, decoded.SchemaVersion)
	require.Equal(t, "ok", usage.StatusOf(nil))
}

func TestSendFailures(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("secret body"))
	}))
	defer srv.Close()

	err := usage.Send(t.Context(), usage.NewClient(), srv.URL, &usage.Report{})
	require.Error(t, err)
	require.Equal(t, "error: HTTP 500", usage.StatusOf(err))

	// An unreachable receiver: a closed port.
	listener, listenErr := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	require.NoError(t, listenErr)

	addr := listener.Addr().String()
	require.NoError(t, listener.Close())

	err = usage.Send(t.Context(), usage.NewClient(), "http://"+addr, &usage.Report{})
	require.Error(t, err)
	require.Equal(t, "error: network", usage.StatusOf(err))

	err = usage.Send(t.Context(), usage.NewClient(), "http://bad host/%zz", &usage.Report{})
	require.Error(t, err)
}

func TestSendTimeoutAndDNSClasses(t *testing.T) {
	t.Parallel()

	slow := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)

		select {
		case <-r.Context().Done():
		case <-time.After(2 * time.Second):
		}
	}))
	defer slow.Close()

	client := usage.NewClient()
	client.Timeout = 50 * time.Millisecond

	err := usage.Send(t.Context(), client, slow.URL, &usage.Report{})
	require.Equal(t, "error: timeout", usage.StatusOf(err))

	err = usage.Send(t.Context(), usage.NewClient(), "http://does-not-exist.invalid/", &usage.Report{})
	require.Error(t, err)
	require.Contains(t, []string{"error: dns", "error: network"}, usage.StatusOf(err))
}
