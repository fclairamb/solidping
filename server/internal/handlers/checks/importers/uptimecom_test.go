package importers_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/handlers/checks/importers"
)

const uptimeComTestToken = "uc_super_secret_token_value"

// uptimeComServer is a fake Uptime.com API v1 serving the fixture page by page.
type uptimeComServer struct {
	*httptest.Server
	mu    sync.Mutex
	auths []string
	paths []string
}

func newUptimeComServer(t *testing.T, status int) *uptimeComServer {
	t.Helper()

	var page struct {
		Results []json.RawMessage `json:"results"`
	}

	require.NoError(t, json.Unmarshal(readFixture(t, "uptimecom-checks.json"), &page))

	srv := &uptimeComServer{}

	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/checks/", func(w http.ResponseWriter, r *http.Request) {
		srv.mu.Lock()
		srv.auths = append(srv.auths, r.Header.Get("Authorization"))
		srv.paths = append(srv.paths, r.URL.RequestURI())
		srv.mu.Unlock()

		if status != 0 {
			w.WriteHeader(status)
			_, _ = w.Write([]byte(`{"detail":"echo ` + r.Header.Get("Authorization") + `"}`))

			return
		}

		size, _ := strconv.Atoi(r.URL.Query().Get("page_size"))
		number, _ := strconv.Atoi(r.URL.Query().Get("page"))
		start := (number - 1) * size
		end := min(start+size, len(page.Results))

		var next any
		if end < len(page.Results) {
			// A hostile next link: the converter must never follow it.
			next = "https://evil.example/steal?page=" + strconv.Itoa(number+1)
		}

		body, err := json.Marshal(map[string]any{
			"count": len(page.Results), "next": next, "results": page.Results[start:end],
		})
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)

			return
		}

		_, _ = w.Write(body)
	})

	srv.Server = httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	return srv
}

func uptimeComTokenBody(t *testing.T) []byte {
	t.Helper()

	body, err := json.Marshal(map[string]string{"token": uptimeComTestToken})
	require.NoError(t, err)

	return body
}

func TestUptimeComConverterGoldenFromPastedList(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	conv := importers.NewUptimeComConverter(importers.UptimeComOptions{})
	r.Equal("uptime-com", conv.Source())

	result, err := conv.Convert(readFixture(t, "uptimecom-checks.json"))
	r.NoError(err)
	r.Len(result.Document.Checks, 14, "the transaction and page speed checks are skipped")

	assertGolden(t, "uptimecom", result)
}

func TestUptimeComConverterMapping(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	conv := importers.NewUptimeComConverter(importers.UptimeComOptions{})
	result, err := conv.Convert(readFixture(t, "uptimecom-checks.json"))
	r.NoError(err)

	bySlug := map[string]int{}
	for i, check := range result.Document.Checks {
		bySlug[check.Slug] = i
	}

	website := result.Document.Checks[bySlug["website"]]
	r.Equal("http", website.Type)
	r.Equal("1m", website.Period)
	r.Equal("https://www.acme.com/health", website.Config["url"])
	r.Equal("ok", website.Config["body_expect"])
	r.Equal(200, website.Config["expected_status"])
	r.Equal("20s", website.Config["timeout"])
	r.Equal(map[string]any{"Accept": "application/json"}, website.Config["headers"])
	r.Equal(map[string]any{"Authorization": "Bearer abc123"}, website.Config["secretHeaders"])
	r.Equal(map[string]string{"production": "true", "web-team": "true"}, website.Labels)
	r.Equal("Main site", website.Description)

	login := result.Document.Checks[bySlug["api-login"]]
	r.False(login.Enabled)
	r.Equal("http://api.acme.com:8080/login", login.Config["url"])
	r.Equal("POST", login.Config["method"])
	r.Equal("error|fail", login.Config["body_pattern_reject"])
	r.Equal([]any{"200", "201"}, login.Config["expected_status_codes"])
	r.NotContains(login.Config, "basicAuth")

	dnsA := result.Document.Checks[bySlug["dns-a"]]
	r.Equal("1.1.1.1:53", dnsA.Config["nameserver"])
	r.Equal([]any{"192.0.2.1", "192.0.2.2"}, dnsA.Config["expected_ips"])

	mx := result.Document.Checks[bySlug["dns-mx"]]
	r.Equal([]any{"mail.acme.com"}, mx.Config["expected_values"])

	smtp := result.Document.Checks[bySlug["mail-relay"]]
	r.Equal("smtp", smtp.Type)
	r.Equal(true, smtp.Config["starttls"])

	cert := result.Document.Checks[bySlug["certificate"]]
	r.Equal("ssl", cert.Type)
	r.Equal(14, cert.Config["criticalDays"])

	domain := result.Document.Checks[bySlug["domain-expiry"]]
	r.Equal("domain", domain.Type)
	r.Equal(30, domain.Config["thresholdDays"])

	r.Equal("heartbeat", result.Document.Checks[bySlug["nightly-backup"]].Type)

	messages := make([]string, 0, len(result.Warnings))
	for _, w := range result.Warnings {
		messages = append(messages, w.Item+": "+w.Message)
	}

	joined := strings.Join(messages, "\n")
	r.Contains(joined, "Checkout flow: check skipped")
	r.Contains(joined, "Page speed: check skipped")
	r.Contains(joined, "Regex page: status code rule")
	r.Contains(joined, "contact groups, escalations and probe locations are not imported")
	r.NotContains(joined, "secret\"", "a credential is never echoed")
	r.NotContains(joined, "abc123")
}

func TestUptimeComConverterAcceptsOtherPastedShapes(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	conv := importers.NewUptimeComConverter(importers.UptimeComOptions{})

	single := `{"pk":1,"name":"One","check_type":"ICMP","msp_address":"acme.com","msp_interval":1}`

	for _, input := range []string{
		single,
		"[" + single + "]",
		`[{"count":1,"results":[` + single + `]}]`,
	} {
		result, err := conv.Convert([]byte(input))
		r.NoError(err, input)
		r.Len(result.Document.Checks, 1)
		r.Equal("icmp", result.Document.Checks[0].Type)
	}

	_, err := conv.Convert([]byte(`{}`))
	r.ErrorIs(err, importers.ErrUptimeComTokenRequired)
}

func TestUptimeComConverterFetchesEveryPage(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	srv := newUptimeComServer(t, 0)
	conv := importers.NewUptimeComConverter(importers.UptimeComOptions{BaseURL: srv.URL, PageSize: 5})

	result, err := conv.ConvertContext(t.Context(), uptimeComTokenBody(t))
	r.NoError(err)
	r.Len(result.Document.Checks, 14)

	srv.mu.Lock()
	defer srv.mu.Unlock()

	r.Len(srv.paths, 4, "16 checks by 5 is 4 pages")
	r.Equal("/api/v1/checks/?page_size=5&page=4", srv.paths[3])

	for _, auth := range srv.auths {
		r.Equal("Token "+uptimeComTestToken, auth)
	}
}

func TestUptimeComConverterNeverLeaksTheToken(t *testing.T) {
	t.Parallel()

	for _, status := range []int{http.StatusUnauthorized, http.StatusTooManyRequests, http.StatusInternalServerError} {
		t.Run(strconv.Itoa(status), func(t *testing.T) {
			t.Parallel()
			r := require.New(t)

			srv := newUptimeComServer(t, status)
			conv := importers.NewUptimeComConverter(importers.UptimeComOptions{BaseURL: srv.URL})

			_, err := conv.ConvertContext(t.Context(), uptimeComTokenBody(t))
			r.Error(err)
			r.NotContains(err.Error(), uptimeComTestToken)

			switch status {
			case http.StatusUnauthorized:
				r.ErrorIs(err, importers.ErrUptimeComUnauthorized)
			case http.StatusTooManyRequests:
				r.ErrorIs(err, importers.ErrUptimeComRateLimited)
			default:
				r.ErrorIs(err, importers.ErrUptimeComAPI)
			}
		})
	}
}

func TestUptimeComConvertEndpoint(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	harness := newConvertHarness(t, "")

	rec := harness.post(t, "uptime-com", false, readFixture(t, "uptimecom-checks.json"))
	r.Equal(http.StatusOK, rec.Code, rec.Body.String())

	var resp importers.ConvertResult
	r.NoError(json.Unmarshal(rec.Body.Bytes(), &resp))
	r.Equal("uptime-com", resp.Source)
	r.Equal(14, resp.Converted)
	r.Equal(14, resp.Created, "%+v", resp.Errors)
	r.Empty(resp.Errors)
}
