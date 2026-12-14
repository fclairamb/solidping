package checkjs

import (
	"bufio"
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dop251/goja"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkers/checkbrowser"
	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/checkers/checkhttp"
)

// itemStore backs the create/read/delete fixture below.
type itemStore struct {
	mu     sync.Mutex
	items  map[string]string
	nextID int
}

func newItemStore() *itemStore {
	return &itemStore{items: make(map[string]string)}
}

// docsFixtureServer builds the httptest server every "run" example in the doc
// executes against. One server, one mux, one place to see what every example
// assumes about the world — matching env.BASE_URL for every tagged example.
//
// Credentials used throughout: username "alice", password "hunter2" — the
// exact values the doc-example executors below configure via env/secrets.
func docsFixtureServer(t *testing.T) *httptest.Server {
	t.Helper()

	const (
		validUser  = "alice"
		validPass  = "hunter2"
		bearerTok  = "tok-xyz"
		csrfCookie = "csrf=abc123"
		sessionVal = "sess-1"
	)

	store := newItemStore()
	mux := http.NewServeMux()

	mux.HandleFunc("/health", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"ok","latencyMs":42}`))
	})

	mux.HandleFunc("/login", func(w http.ResponseWriter, req *http.Request) {
		body := readAll(req)
		if strings.Contains(body, `"username":"`+validUser+`"`) && strings.Contains(body, `"password":"`+validPass+`"`) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"token":"` + bearerTok + `"}`))

			return
		}

		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"invalid credentials"}`))
	})

	mux.HandleFunc("/me", func(w http.ResponseWriter, req *http.Request) {
		if req.Header.Get("Authorization") == "Bearer "+bearerTok {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"user":"` + validUser + `"}`))

			return
		}

		w.WriteHeader(http.StatusUnauthorized)
	})

	mux.HandleFunc("/form/login", func(w http.ResponseWriter, req *http.Request) {
		if req.Method == http.MethodGet {
			http.SetCookie(w, &http.Cookie{Name: "csrf", Value: "abc123", Path: "/"})
			_, _ = w.Write([]byte("login form"))

			return
		}

		if !strings.Contains(req.Header.Get("Cookie"), csrfCookie) {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte("missing csrf cookie"))

			return
		}

		body := readAll(req)
		values, err := parseFormBody(req.Context(), body)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)

			return
		}

		if values.Get("username") == validUser && values.Get("password") == validPass {
			http.SetCookie(w, &http.Cookie{Name: "session", Value: sessionVal, Path: "/"})
			w.Header().Set("Location", "/dashboard")
			w.WriteHeader(http.StatusFound)

			return
		}

		// A failed login is NOT a redirect — mirrors the real-world Keycloak
		// behavior the spec's problem statement describes: success is a 302,
		// failure is a 200 with an error page.
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("invalid credentials"))
	})

	mux.HandleFunc("/dashboard", func(w http.ResponseWriter, req *http.Request) {
		cookie, err := req.Cookie("session")
		if err == nil && cookie.Value == sessionVal {
			_, _ = w.Write([]byte("welcome"))

			return
		}

		w.WriteHeader(http.StatusUnauthorized)
	})

	mux.HandleFunc("/basic", func(w http.ResponseWriter, req *http.Request) {
		user, pass, ok := req.BasicAuth()
		if ok && user == validUser && pass == validPass {
			_, _ = w.Write([]byte("ok"))

			return
		}

		w.WriteHeader(http.StatusUnauthorized)
	})

	mux.HandleFunc("/items", func(w http.ResponseWriter, req *http.Request) {
		if req.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)

			return
		}

		store.mu.Lock()
		store.nextID++
		id := strconv.Itoa(store.nextID)
		store.items[id] = readAll(req)
		store.mu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":"` + id + `"}`))
	})

	mux.HandleFunc("/items/", func(w http.ResponseWriter, req *http.Request) {
		id := strings.TrimPrefix(req.URL.Path, "/items/")

		switch req.Method {
		case http.MethodGet:
			store.mu.Lock()
			body, ok := store.items[id]
			store.mu.Unlock()

			if !ok {
				w.WriteHeader(http.StatusNotFound)

				return
			}

			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"` + id + `","body":` + strconv.Quote(body) + `}`))
		case http.MethodDelete:
			store.mu.Lock()
			delete(store.items, id)
			store.mu.Unlock()

			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	})

	mux.HandleFunc("/agg/ok", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	})

	mux.HandleFunc("/agg/bad", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	})

	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	return server
}

// readAll reads a fixture request body. It deliberately does not use
// require/t: it runs inside an http.HandlerFunc on the server's own
// goroutine, not the test goroutine, and testify's require must never be
// called off the test goroutine. A read failure here just yields an empty
// body, which fails the surrounding assertion the normal way.
func readAll(req *http.Request) string {
	body, err := io.ReadAll(req.Body)
	if err != nil {
		return ""
	}

	return string(body)
}

// parseFormBody parses a application/x-www-form-urlencoded body without
// pulling in net/http's request-bound form parser (the fixture reads the body
// itself via readAll above, so req.ParseForm has nothing left to read).
func parseFormBody(ctx context.Context, body string) (formValues, error) {
	req, err := http.NewRequestWithContext(
		ctx, http.MethodPost, "http://example.invalid/", strings.NewReader(body))
	if err != nil {
		return nil, err
	}

	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	if err := req.ParseForm(); err != nil {
		return nil, err
	}

	return formValues(req.Form), nil
}

type formValues map[string][]string

func (v formValues) Get(key string) string {
	vals := v[key]
	if len(vals) == 0 {
		return ""
	}

	return vals[0]
}

// runDocExample executes a script exactly as Execute() would: same wrapper,
// same config shape.
func runDocExample(t *testing.T, script string, env, secrets map[string]string) *checkerdef.Result {
	t.Helper()

	checker := &JSChecker{}

	result, err := checker.Execute(context.Background(), &JSConfig{
		Script:  script,
		Timeout: 10 * time.Second,
		Env:     env,
		Secrets: secrets,
	})
	require.NoError(t, err)
	require.NotNil(t, result)

	return result
}

// TestSamplesCompile runs every sample GetSampleConfigs ships — including the
// two promoted from this page (bearer-chain, aggregate-subchecks) — through
// the same compile step as the doc page, so a sample cannot silently drift
// into a syntax error the picker would only surface when a user opened it.
func TestSamplesCompile(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	checker := &JSChecker{}
	samples := checker.GetSampleConfigs(nil)
	r.NotEmpty(samples)

	for _, sample := range samples {
		script, ok := sample.Config["script"].(string)
		r.True(ok, "sample %q has no script", sample.Name)

		wrapped := "(function() {\n" + script + "\n})()"
		_, err := goja.Compile(sample.Slug, wrapped, true)
		r.NoError(err, "sample %q failed to compile", sample.Name)
	}
}

// TestSamplesBearerChainAndAggregateRun executes the two promoted samples
// against the SAME fixture the doc page examples use, with the same
// credentials a user would substitute for the placeholders — keeping the
// sample picker honest, not just the docs page.
//
//nolint:paralleltest // mutates the package-level ResolveChecker global
func TestSamplesBearerChainAndAggregateRun(t *testing.T) {
	r := require.New(t)

	server := docsFixtureServer(t)

	checker := &JSChecker{}
	samples := checker.GetSampleConfigs(nil)

	var bearerScript, aggregateScript string

	for _, sample := range samples {
		script, _ := sample.Config["script"].(string)

		switch sample.Slug {
		case sampleBearerChainSlug:
			bearerScript = script
		case sampleAggregateSlug:
			aggregateScript = script
		}
	}

	r.NotEmpty(bearerScript, "expected a promoted bearer-token sample")
	r.NotEmpty(aggregateScript, "expected a promoted aggregate-subchecks sample")

	bearerResult := runDocExample(t, bearerScript,
		map[string]string{"BASE_URL": server.URL, "USERNAME": "alice"},
		map[string]string{"PASSWORD": "hunter2"},
	)
	r.Equal("up", bearerResult.Status.String(), "output: %#v", bearerResult.Output)

	previous := ResolveChecker
	t.Cleanup(func() { ResolveChecker = previous })
	ResolveChecker = func(checkType checkerdef.CheckType) (checkerdef.Checker, checkerdef.Config, bool) {
		if checkType != checkerdef.CheckTypeHTTP {
			return nil, nil, false
		}

		return &checkhttp.HTTPChecker{}, &checkhttp.HTTPConfig{}, true
	}

	aggResult := runDocExample(t, aggregateScript, map[string]string{
		"URL_1": server.URL + "/agg/ok",
		"URL_2": server.URL + "/agg/ok",
		"URL_3": server.URL + "/agg/bad",
	}, nil)
	r.Equal("down", aggResult.Status.String(), "output: %#v", aggResult.Output)
}

// TestBrowserLoginSampleRunsAtTheBrowserFloor: a sample the server would
// refuse to save is worse than no sample. A script that opens a browser
// inherits the browser check's floor, so this one's period must clear it.
func TestBrowserLoginSampleRunsAtTheBrowserFloor(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	checker := &JSChecker{}

	for _, sample := range checker.GetSampleConfigs(nil) {
		script, _ := sample.Config["script"].(string)
		cfg := &JSConfig{Script: script}

		hint := cfg.MinPeriodHint()
		if hint == 0 {
			continue
		}

		r.Equal(sampleBrowserLoginSlug, sample.Slug,
			"only the browser sample should raise the period floor")
		r.GreaterOrEqual(sample.Period, hint,
			"sample %q would be refused by its own period floor", sample.Slug)
	}
}

// redisFixtureServer is a minimal RESP server: AUTH with the right password
// answers `+OK`, anything else `-ERR`, and PING only answers `+PONG` once the
// connection has authenticated — so an example that skipped the AUTH step could
// not pass by accident.
func redisFixtureServer(t *testing.T, password string) string {
	t.Helper()

	return startTCPFixture(t, func(conn net.Conn) {
		reader := bufio.NewReader(conn)
		authed := false

		for {
			line, err := reader.ReadString('\n')
			if err != nil {
				return
			}

			switch {
			case strings.HasPrefix(line, "AUTH "):
				if strings.TrimSpace(strings.TrimPrefix(line, "AUTH ")) == password {
					authed = true

					_, _ = conn.Write([]byte("+OK\r\n"))
				} else {
					_, _ = conn.Write([]byte("-ERR invalid password\r\n"))
				}
			case strings.HasPrefix(line, "PING"):
				if authed {
					_, _ = conn.Write([]byte("+PONG\r\n"))
				} else {
					_, _ = conn.Write([]byte("-NOAUTH Authentication required.\r\n"))
				}
			default:
				_, _ = conn.Write([]byte("-ERR unknown command\r\n"))
			}
		}
	}).addr()
}

// TestRedisPingSampleRuns executes the PROMOTED sample (not the fence) against
// the RESP fixture, so the sample picker is kept honest too.
func TestRedisPingSampleRuns(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	checker := &JSChecker{}

	var sampleScript string

	for _, sample := range checker.GetSampleConfigs(nil) {
		if sample.Slug == sampleTCPRedisPingSlug {
			sampleScript, _ = sample.Config["script"].(string)
		}
	}

	r.NotEmpty(sampleScript)

	result := runDocExample(t,
		sampleScript,
		map[string]string{"REDIS_ADDR": redisFixtureServer(t, "hunter2")},
		map[string]string{"REDIS_PASSWORD": "hunter2"},
	)

	r.Equal("up", result.Status.String(), "output: %#v", result.Output)
}

// liveBrowserSettings picks the browser backend this test should drive: a
// configured CDP endpoint first, else a Chrome installed on this machine,
// found with checkbrowser's OWN lookup so "the test ran" and "the checker
// would have worked" cannot disagree.
//
// The exec fallback is skipped under CI, for the reason spelled out in full on
// checkbrowser's copy of this helper: a GitHub runner ships a Chrome that
// cannot start ("No usable sandbox!"), --no-sandbox is refused because the exec
// path is production code that browses arbitrary customer URLs, and turning the
// launch error into a skip is the "green while proving nothing" pattern spec
// 2026-09-12-05 exists to kill. Set SP_CHECKERS_BROWSER_CDP_URL to run this for
// real on CI.
func liveBrowserSettings() (checkbrowser.Settings, bool) {
	if cdpURL := os.Getenv("SP_CHECKERS_BROWSER_CDP_URL"); cdpURL != "" {
		return checkbrowser.Settings{CDPURL: cdpURL}, true
	}

	if os.Getenv("CI") != "" {
		return checkbrowser.Settings{}, false
	}

	if path := checkbrowser.FindChromeBinary(""); path != "" {
		return checkbrowser.Settings{ChromePath: path}, true
	}

	return checkbrowser.Settings{}, false
}

// browserReachableURL rewrites a local httptest URL into one BOTH the test
// process and the BROWSER can reach.
//
// A Chrome in a container cannot dial this process's 127.0.0.1, and the doc
// example deliberately uses ONE base URL for the page and for the http.get
// that follows it — so a name only the container resolves would break the
// second half. This machine's outbound-route address satisfies both, and
// SP_TEST_BROWSER_HOST overrides it for a setup where it does not (a Chrome
// sharing this network namespace wants 127.0.0.1).
func browserReachableURL(t *testing.T, rawURL string) string {
	t.Helper()

	alias := os.Getenv("SP_TEST_BROWSER_HOST")
	if alias == "" {
		alias = outboundHost(t)
	}

	_, port, err := net.SplitHostPort(strings.TrimPrefix(rawURL, "http://"))
	require.NoError(t, err, "unexpected httptest URL %q", rawURL)

	return "http://" + net.JoinHostPort(alias, port)
}

// outboundHost reports the local address this machine would use to reach the
// outside world. The UDP "connection" sends nothing — it only makes the kernel
// pick a route — so this works offline and costs a syscall.
func outboundHost(t *testing.T) string {
	t.Helper()

	conn, err := net.Dial("udp", "203.0.113.1:9") //nolint:noctx // no packet is sent; this only picks a route
	require.NoError(t, err, "cannot determine a browser-reachable host address")

	defer func() { _ = conn.Close() }()

	host, _, err := net.SplitHostPort(conn.LocalAddr().String())
	require.NoError(t, err)

	return host
}
