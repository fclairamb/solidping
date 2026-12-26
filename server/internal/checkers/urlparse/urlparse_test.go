package urlparse

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
)

const (
	hostExample      = "example.com"
	hostGoogleDNS    = "8.8.8.8"
	urlPingGoogleDNS = "ping://8.8.8.8"
	urlDNSGoogleEx   = "dns://8.8.8.8/example.com"
	urlDNSSystemRes  = "dns:///example.com"
)

func TestParse(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		url        string
		wantType   checkerdef.CheckType
		wantHost   string
		wantPort   int
		wantTLS    bool
		wantRecord string
		wantDomain string
		wantErr    bool
	}{
		// HTTP
		{
			"http basic", "http://example.com",
			checkerdef.CheckTypeHTTP, hostExample, 0, false, "", "", false,
		},
		{
			"https basic", "https://example.com",
			checkerdef.CheckTypeHTTP, hostExample, 0, true, "", "", false,
		},
		{
			"https with port", "https://example.com:8443",
			checkerdef.CheckTypeHTTP, hostExample, 8443, true, "", "", false,
		},
		{
			"https with path", "https://example.com/api/v1",
			checkerdef.CheckTypeHTTP, hostExample, 0, true, "", "", false,
		},

		// TCP
		{
			"tcp basic", "tcp://example.com:3306",
			checkerdef.CheckTypeTCP, hostExample, 3306, false, "", "", false,
		},
		{
			"tcps basic", "tcps://example.com:443",
			checkerdef.CheckTypeTCP, hostExample, 443, true, "", "", false,
		},
		{"tcp no port", "tcp://example.com", "", "", 0, false, "", "", true},

		// ICMP (ping)
		{
			"ping basic", urlPingGoogleDNS,
			checkerdef.CheckTypeICMP, hostGoogleDNS, 0, false, "", "", false,
		},
		{
			"icmp basic", "icmp://google.com",
			checkerdef.CheckTypeICMP, "google.com", 0, false, "", "", false,
		},

		// DNS - new format: dns://resolver/domain?type=X
		{
			"dns with resolver", "dns://8.8.8.8/example.com",
			checkerdef.CheckTypeDNS, hostGoogleDNS, 0, false, "A", hostExample, false,
		},
		{
			"dns with type", "dns://8.8.8.8/example.com?type=MX",
			checkerdef.CheckTypeDNS, hostGoogleDNS, 0, false, "MX", hostExample, false,
		},
		{
			"dns with port", "dns://8.8.8.8:53/example.com?type=AAAA",
			checkerdef.CheckTypeDNS, hostGoogleDNS, 53, false, "AAAA", hostExample, false,
		},
		{
			"dns system resolver", "dns:///example.com",
			checkerdef.CheckTypeDNS, "", 0, false, "A", hostExample, false,
		},
		{
			"dns system resolver MX", "dns:///example.com?type=MX",
			checkerdef.CheckTypeDNS, "", 0, false, "MX", hostExample, false,
		},
		{
			"dns cloudflare", "dns://1.1.1.1/google.com?type=TXT",
			checkerdef.CheckTypeDNS, "1.1.1.1", 0, false, "TXT", "google.com", false,
		},
		{
			"dns hostname resolver", "dns://dns.google/example.com",
			checkerdef.CheckTypeDNS, "dns.google", 0, false, "A", hostExample, false,
		},

		// Errors
		{"empty", "", "", "", 0, false, "", "", true},
		{"invalid scheme", "ftp://example.com", "", "", 0, false, "", "", true},
		{"no host http", "https://", "", "", 0, false, "", "", true},
		{"dns no domain", "dns://8.8.8.8/", "", "", 0, false, "", "", true},
		{
			"dns invalid type", "dns://8.8.8.8/example.com?type=INVALID",
			"", "", 0, false, "", "", true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			r := require.New(t)
			parsed, err := Parse(tt.url)

			if tt.wantErr {
				r.Error(err)
				return
			}

			r.NoError(err)
			r.Equal(tt.wantType, parsed.CheckType)
			r.Equal(tt.wantHost, parsed.Host)
			r.Equal(tt.wantPort, parsed.Port)
			r.Equal(tt.wantTLS, parsed.TLS)
			r.Equal(tt.wantRecord, parsed.RecordType)
			r.Equal(tt.wantDomain, parsed.DNSDomain)
		})
	}
}

func TestSuggestNameSlug(t *testing.T) {
	t.Parallel()

	tests := []struct {
		url      string
		wantName string
		wantSlug string
	}{
		{"https://google.com", "google.com (http)", "google-com"},
		{"tcp://db.example.com:3306", "db.example.com (tcp)", "db-example-com-3306"},
		{"tcps://db.example.com:443", "db.example.com (tcp)", "db-example-com"},
		{urlPingGoogleDNS, "8.8.8.8 (icmp)", "8-8-8-8"},
		{"icmp://1.1.1.1", "1.1.1.1 (icmp)", "1-1-1-1"},
		// DNS uses domain (not resolver) for name/slug
		{"dns://8.8.8.8/google.com", "google.com (dns)", "google-com"},
		{"dns://1.1.1.1/example.com?type=MX", "example.com (dns)", "example-com"},
		{"dns:///example.com", "example.com (dns)", "example-com"},
	}

	for _, tt := range tests {
		t.Run(tt.url, func(t *testing.T) {
			t.Parallel()

			r := require.New(t)
			parsed, err := Parse(tt.url)
			r.NoError(err)

			name, slug := parsed.SuggestNameSlug()
			r.Equal(tt.wantName, name)
			r.Equal(tt.wantSlug, slug)
		})
	}
}

func TestResolver(t *testing.T) {
	t.Parallel()

	tests := []struct {
		url          string
		wantResolver string
	}{
		{"dns://8.8.8.8/example.com", hostGoogleDNS},
		{"dns://8.8.8.8:53/example.com", hostGoogleDNS},
		{"dns://8.8.8.8:5353/example.com", "8.8.8.8:5353"},
		{"dns:///example.com", ""},
		{"dns://dns.google/example.com", "dns.google"},
		{"dns://[2001:db8::1]:5353/example.com", "[2001:db8::1]:5353"},
	}

	for _, tt := range tests {
		t.Run(tt.url, func(t *testing.T) {
			t.Parallel()

			r := require.New(t)
			parsed, err := Parse(tt.url)
			r.NoError(err)
			r.Equal(tt.wantResolver, parsed.Resolver())
		})
	}
}

func TestInferCheckType(t *testing.T) {
	t.Parallel()

	tests := []struct {
		url      string
		wantType checkerdef.CheckType
	}{
		{"https://google.com", checkerdef.CheckTypeHTTP},
		{"http://example.com", checkerdef.CheckTypeHTTP},
		{"tcp://example.com:3306", checkerdef.CheckTypeTCP},
		{"tcps://example.com:443", checkerdef.CheckTypeTCP},
		{urlPingGoogleDNS, checkerdef.CheckTypeICMP},
		{"icmp://google.com", checkerdef.CheckTypeICMP},
		{"dns://8.8.8.8/example.com", checkerdef.CheckTypeDNS},
		{"dns:///example.com", checkerdef.CheckTypeDNS},
		// Invalid URLs return empty string
		{"", ""},
		{"ftp://example.com", ""},
		{"invalid-url", ""},
	}

	for _, tt := range tests {
		t.Run(tt.url, func(t *testing.T) {
			t.Parallel()

			r := require.New(t)
			r.Equal(tt.wantType, InferCheckType(tt.url))
		})
	}
}

// TestParseUnixSocket: a unix:// URL is a tcp check on a Unix socket (spec
// 2026-11-24-01).
func TestParseUnixSocket(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	for _, raw := range []string{"unix:///run/app/app.sock", "unix:/run/app/app.sock"} {
		parsed, err := Parse(raw)
		r.NoError(err, raw)
		r.Equal(checkerdef.CheckTypeTCP, parsed.CheckType, raw)
		r.Equal("/run/app/app.sock", parsed.Socket, raw)
		r.Empty(parsed.Host, raw)
		r.False(parsed.TLS, raw)

		name, slug := parsed.SuggestNameSlug()
		r.Equal("/run/app/app.sock (tcp)", name)
		r.Equal("run-app-app-sock", slug)
	}

	_, err := Parse("unix://host/run/app.sock")
	r.Error(err, "a unix URL has no host")

	_, err = Parse("unix://")
	r.Error(err, "a unix URL needs a path")

	r.Equal(checkerdef.CheckTypeTCP, InferCheckType("unix:///run/app/app.sock"))
}

// TestParseHTTPUnix: an http+unix URL is an http check through a socket (spec
// 2026-11-24-02); https+unix is refused.
func TestParseHTTPUnix(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	parsed, err := Parse("http+unix:///run/app/app.sock:/health?x=1")
	r.NoError(err)
	r.Equal(checkerdef.CheckTypeHTTP, parsed.CheckType)
	r.Equal("/run/app/app.sock", parsed.Socket)
	r.Equal("http://localhost/health?x=1", parsed.HTTPURL())
	r.False(parsed.TLS)

	_, err = Parse("https+unix:///run/app/app.sock:/health")
	r.Error(err)

	_, err = Parse("http+unix:///run/app/app.sock")
	r.Error(err, "the request part is required")

	r.Equal(checkerdef.CheckTypeHTTP, InferCheckType("http+unix:///run/app/app.sock:/health"))
}

// TestParseRedisPostgresUnix: redis+unix and postgres+unix URLs carry the
// socket and the query (spec 2026-11-24-03).
func TestParseRedisPostgresUnix(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	parsed, err := Parse("redis+unix:///run/redis/redis.sock?db=2")
	r.NoError(err)
	r.Equal(checkerdef.CheckTypeRedis, parsed.CheckType)
	r.Equal("/run/redis/redis.sock", parsed.Socket)
	r.Equal("db=2", parsed.Query)
	r.Empty(parsed.Host)

	parsed, err = Parse("postgres+unix:///var/run/postgresql/.s.PGSQL.5432?dbname=app&user=monitor")
	r.NoError(err)
	r.Equal(checkerdef.CheckTypePostgreSQL, parsed.CheckType)
	r.Equal("/var/run/postgresql/.s.PGSQL.5432", parsed.Socket)
	r.Equal("dbname=app&user=monitor", parsed.Query)

	_, err = Parse("redis+unix://host/run/redis.sock")
	r.Error(err, "no host on a socket URL")

	r.Equal(checkerdef.CheckTypeRedis, InferCheckType("redis+unix:///run/redis/redis.sock"))
}

// TestParseMySQLMongoSMTPUnix: mysql+unix, mongodb+unix and smtp+unix URLs
// carry the socket and the query (spec 2026-11-24-04).
func TestParseMySQLMongoSMTPUnix(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	cases := []struct {
		url   string
		check checkerdef.CheckType
		sock  string
		query string
	}{
		{
			"mysql+unix:///run/mysqld/mysqld.sock?user=monitor&db=app",
			checkerdef.CheckTypeMySQL, "/run/mysqld/mysqld.sock", "user=monitor&db=app",
		},
		{
			"mongodb+unix:///tmp/mongodb-27017.sock?db=admin",
			checkerdef.CheckTypeMongoDB, "/tmp/mongodb-27017.sock", "db=admin",
		},
		{
			"smtp+unix:///run/postfix/submission.sock",
			checkerdef.CheckTypeSMTP, "/run/postfix/submission.sock", "",
		},
	}

	for _, tc := range cases {
		parsed, err := Parse(tc.url)
		r.NoError(err, tc.url)
		r.Equal(tc.check, parsed.CheckType)
		r.Equal(tc.sock, parsed.Socket)
		r.Equal(tc.query, parsed.Query)
		r.Empty(parsed.Host)
		r.Equal(tc.check, InferCheckType(tc.url))
	}

	_, err := Parse("mysql+unix://host/run/mysqld/mysqld.sock")
	r.Error(err, "no host on a socket URL")
}
