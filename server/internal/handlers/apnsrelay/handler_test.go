package apnsrelay

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/httpx"
)

const (
	testKeyID  = "KEY1234567"
	testTeamID = "TEAM123456"
)

func testKeyPEM(t *testing.T) (*ecdsa.PrivateKey, string) {
	t.Helper()

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)

	der, err := x509.MarshalPKCS8PrivateKey(key)
	require.NoError(t, err)

	return key, string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
}

// apple is a stand-in for APNs that records the last notification.
type apple struct {
	status  int
	reason  string
	path    string
	headers http.Header
	body    []byte
	calls   int
}

func (a *apple) ServeHTTP(writer http.ResponseWriter, req *http.Request) {
	a.calls++
	a.path, a.headers = req.URL.Path, req.Header.Clone()
	a.body, _ = io.ReadAll(req.Body)

	writer.WriteHeader(a.status)

	if a.reason != "" {
		_, _ = io.WriteString(writer, `{"reason":"`+a.reason+`"}`)
	}
}

func newRelay(t *testing.T, fake *apple, privateKey string) http.Handler {
	t.Helper()

	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)

	handler := NewHandler(t.Context(), &config.Config{
		APNS: config.APNSConfig{PrivateKey: privateKey, KeyID: testKeyID, TeamID: testTeamID},
	})
	handler.hosts = map[string]string{environmentSandbox: server.URL}

	router := httpx.New()
	router.POST("/push/apns/:environment/:token", handler.Push)
	router.GET("/association", handler.SiteAssociation)

	return router
}

func push(t *testing.T, relay http.Handler, path string, body []byte) *httptest.ResponseRecorder {
	t.Helper()

	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, path, bytes.NewReader(body))
	req.Header.Set("Content-Encoding", "aes128gcm")
	req.Header.Set("TTL", "86400")

	rec := httptest.NewRecorder()
	relay.ServeHTTP(rec, req)

	return rec
}

func TestPushForwardsTheEncryptedBody(t *testing.T) {
	t.Parallel()

	key, keyPEM := testKeyPEM(t)
	token := strings.Repeat("ab", 32)
	body := bytes.Repeat([]byte{0xff}, maxBody)

	// The key is accepted as PEM text and as that text base64-encoded.
	for _, privateKey := range []string{keyPEM, base64.StdEncoding.EncodeToString([]byte(keyPEM))} {
		r := require.New(t)
		fake := &apple{status: http.StatusOK}
		rec := push(t, newRelay(t, fake, privateKey), "/push/apns/sandbox/"+token, body)
		r.Equal(http.StatusCreated, rec.Code, rec.Body.String())

		r.Equal("/3/device/"+token, fake.path)
		r.Equal("io.solidping.app", fake.headers.Get("Apns-Topic"))
		r.Equal("alert", fake.headers.Get("Apns-Push-Type"))

		expires, err := strconv.ParseInt(fake.headers.Get("Apns-Expiration"), 10, 64)
		r.NoError(err)
		r.WithinDuration(time.Now().Add(24*time.Hour), time.Unix(expires, 0), time.Minute)

		bearer := strings.TrimPrefix(fake.headers.Get("Authorization"), "bearer ")
		parsed, err := jwt.Parse(bearer, func(*jwt.Token) (any, error) { return &key.PublicKey, nil },
			jwt.WithValidMethods([]string{"ES256"}), jwt.WithIssuer(testTeamID))
		r.NoError(err)
		r.Equal(testKeyID, parsed.Header["kid"])

		// The largest accepted body still fits Apple's limit.
		r.LessOrEqual(len(fake.body), 4096)

		var sent payload
		r.NoError(json.Unmarshal(fake.body, &sent))
		r.Equal(1, sent.APS.MutableContent)
		r.Equal(base64.StdEncoding.EncodeToString(body), sent.WebPush)
	}
}

func TestPushMapsApplesAnswer(t *testing.T) {
	t.Parallel()

	_, keyPEM := testKeyPEM(t)

	for _, tc := range []struct {
		status int
		reason string
		want   int
	}{
		{http.StatusGone, "Unregistered", http.StatusGone},
		{http.StatusBadRequest, "BadDeviceToken", http.StatusGone},
		{http.StatusBadRequest, "DeviceTokenNotForTopic", http.StatusGone},
		{http.StatusTooManyRequests, "TooManyRequests", http.StatusTooManyRequests},
		// Our own fault: a server must not drop the phone for it.
		{http.StatusForbidden, "InvalidProviderToken", http.StatusBadGateway},
		{http.StatusInternalServerError, "", http.StatusBadGateway},
	} {
		fake := &apple{status: tc.status, reason: tc.reason}
		rec := push(t, newRelay(t, fake, keyPEM), "/push/apns/sandbox/"+strings.Repeat("ab", 32), []byte("x"))
		require.Equalf(t, tc.want, rec.Code, "%d %s", tc.status, tc.reason)
	}
}

func TestPushRefusesWithoutCallingApple(t *testing.T) {
	t.Parallel()

	_, keyPEM := testKeyPEM(t)
	valid := "/push/apns/sandbox/" + strings.Repeat("ab", 32)

	for name, tc := range map[string]struct {
		key, path string
		body      []byte
		want      int
	}{
		"no push key":         {"", valid, []byte("x"), http.StatusNotFound},
		"invalid push key":    {"bm90IGEga2V5", valid, []byte("x"), http.StatusNotFound},
		"unknown environment": {keyPEM, "/push/apns/other/" + strings.Repeat("ab", 32), []byte("x"), http.StatusNotFound},
		"malformed token":     {keyPEM, "/push/apns/sandbox/zz", []byte("x"), http.StatusNotFound},
		"empty body":          {keyPEM, valid, nil, http.StatusBadRequest},
		"body too large":      {keyPEM, valid, make([]byte, maxBody+1), http.StatusRequestEntityTooLarge},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			fake := &apple{status: http.StatusOK}
			require.Equal(t, tc.want, push(t, newRelay(t, fake, tc.key), tc.path, tc.body).Code)
			require.Zero(t, fake.calls)
		})
	}
}

func TestSiteAssociation(t *testing.T) {
	t.Parallel()

	_, keyPEM := testKeyPEM(t)

	for key, want := range map[string]int{keyPEM: http.StatusOK, "": http.StatusNotFound} {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/association", nil)
		rec := httptest.NewRecorder()
		newRelay(t, &apple{}, key).ServeHTTP(rec, req)
		require.Equal(t, want, rec.Code)

		if want == http.StatusOK {
			require.JSONEq(t, `{"webcredentials":{"apps":["TEAM123456.io.solidping.app"]}}`, rec.Body.String())
		}
	}
}
