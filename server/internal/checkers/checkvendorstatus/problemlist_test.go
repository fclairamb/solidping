package checkvendorstatus

import (
	"encoding/binary"
	"net/http"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/checkers/checkhttp"
	"github.com/fclairamb/solidping/server/internal/checkers/checkvendorstatus/config"
)

const (
	gcpProduct     = "AcmeRun123456"
	gcpOtherProd   = "AcmeStore98765"
	gcpIncidents   = "/incidents.json"
	gcpProducts    = "/products.json"
	awsEventsRoute = "/public/currentevents"
)

func gcpConfig(url string, components ...string) *VendorStatusConfig {
	return &VendorStatusConfig{URL: url, Format: config.FormatGoogleCloud, Components: components}
}

func gcpServer(t *testing.T, body string) string {
	t.Helper()

	server, _ := serveRoutes(t, map[string]route{gcpIncidents: {http.StatusOK, jsonType, body}})

	return server.URL
}

// openIncident is the fixture's open incident with its status_impact replaced.
func gcpWithImpact(t *testing.T, impact string) string {
	t.Helper()

	return strings.Replace(readFixture(t, "googlecloud-acme.json"), "SERVICE_OUTAGE", impact, 1)
}

func TestGoogleCloudStatuses(t *testing.T) {
	t.Parallel()

	for impact, want := range map[string]checkerdef.Status{
		"SERVICE_OUTAGE":      checkerdef.StatusDown,
		"SERVICE_DISRUPTION":  checkerdef.StatusWarning,
		"SERVICE_INFORMATION": checkerdef.StatusUp,
		"SOMETHING_ELSE":      checkerdef.StatusError,
	} {
		url := gcpServer(t, gcpWithImpact(t, impact))

		require.Equal(t, want, run(t, gcpConfig(url)).Status, impact)
		require.Equal(t, want, run(t, gcpConfig(url, gcpProduct)).Status, impact)
		require.Equal(t, checkerdef.StatusUp, run(t, gcpConfig(url, gcpOtherProd)).Status, impact)
	}
}

func TestGoogleCloudMessageAndNoIncident(t *testing.T) {
	t.Parallel()

	result := run(t, gcpConfig(gcpServer(t, readFixture(t, "googlecloud-acme.json")), gcpProduct))
	require.Equal(t, checkerdef.StatusDown, result.Status)
	require.Contains(t, outputError(result), "Acme Run is failing deployments in europe-west1")
	require.Contains(t, outputError(result), "/incidents/acme-open-1")
	require.True(t, strings.HasPrefix(outputError(result), "Google Cloud:"))

	// No open incident at all: up, with or without a component.
	url := gcpServer(t, `[]`)
	require.Equal(t, checkerdef.StatusUp, run(t, gcpConfig(url)).Status)
	require.Equal(t, checkerdef.StatusUp, run(t, gcpConfig(url, gcpProduct)).Status)
}

func TestGoogleCloudClosedIncidentIsIgnored(t *testing.T) {
	t.Parallel()

	closed := `[{"id":"x","end":"2026-11-28T10:00:00+00:00","external_desc":"gone","status_impact":"SERVICE_OUTAGE",` +
		`"affected_products":[{"id":"` + gcpProduct + `"}],"currently_affected_locations":[],"uri":"incidents/x"}]`
	require.Equal(t, checkerdef.StatusUp, run(t, gcpConfig(gcpServer(t, closed), gcpProduct)).Status)

	// Positive control: the same incident without end is read.
	open := strings.Replace(closed, `"end":"2026-11-28T10:00:00+00:00",`, "", 1)
	require.Equal(t, checkerdef.StatusDown, run(t, gcpConfig(gcpServer(t, open), gcpProduct)).Status)
}

func TestGoogleCloudRegionSuffix(t *testing.T) {
	t.Parallel()

	url := gcpServer(t, readFixture(t, "googlecloud-acme.json"))

	require.Equal(t, checkerdef.StatusDown, run(t, gcpConfig(url, gcpProduct+"@europe-west1")).Status)
	require.Equal(t, checkerdef.StatusUp, run(t, gcpConfig(url, gcpProduct+"@us-central1")).Status)

	global := strings.Replace(readFixture(t, "googlecloud-acme.json"), `"id": "europe-west1"`, `"id": "global"`, 1)
	require.Equal(t, checkerdef.StatusDown, run(t, gcpConfig(gcpServer(t, global), gcpProduct+"@us-central1")).Status)
}

func TestGoogleCloudBadDocuments(t *testing.T) {
	t.Parallel()

	for name, r := range map[string]route{
		"not json":   {http.StatusOK, "text/html", "<html></html>"},
		"object":     {http.StatusOK, jsonType, `{"a": 1}`},
		"null":       {http.StatusOK, jsonType, `null`},
		"no id":      {http.StatusOK, jsonType, `[{"external_desc": "x"}]`},
		"http 500":   {http.StatusInternalServerError, "text/plain", "boom"},
		"empty body": {http.StatusOK, jsonType, ""},
	} {
		server, _ := serveRoutes(t, map[string]route{gcpIncidents: r})
		result := run(t, gcpConfig(server.URL, gcpProduct))
		require.Equal(t, checkerdef.StatusError, result.Status, name)
	}
}

func TestGoogleCloudProductsListing(t *testing.T) {
	t.Parallel()

	server, _ := serveRoutes(t, map[string]route{
		gcpProducts: {http.StatusOK, jsonType, readFixture(t, "googlecloud-products-acme.json")},
	})

	outcome, err := fetchGoogleProducts(t.Context(), &checkhttp.HTTPChecker{}, server.URL)
	require.NoError(t, err)
	require.NotNil(t, outcome.summary)
	require.Len(t, outcome.summary.Components, 2)
	require.Equal(t, gcpProduct, outcome.summary.Components[0].ID)
	require.Equal(t, "Acme Run", outcome.summary.Components[0].Name)

	for _, body := range []string{`{}`, `[]`, `{"products":[{"title":"x"}]}`, `nope`} {
		server, _ := serveRoutes(t, map[string]route{gcpProducts: {http.StatusOK, jsonType, body}})
		outcome, err := fetchGoogleProducts(t.Context(), &checkhttp.HTTPChecker{}, server.URL)
		require.NoError(t, err)
		require.Nil(t, outcome.summary, body)
		require.NotEmpty(t, outcome.problem, body)
	}
}

func TestHostFormatDetection(t *testing.T) {
	t.Parallel()

	for rawURL, want := range map[string]string{
		"https://status.cloud.google.com":      config.FormatGoogleCloud,
		"https://health.aws.amazon.com":        config.FormatAWS,
		"https://status.aws.amazon.com":        config.FormatAWS,
		"https://STATUS.aws.amazon.com/":       config.FormatAWS,
		"https://www.githubstatus.com":         "",
		"https://status.cloud.google.com.evil": "",
	} {
		require.Equal(t, want, config.HostFormat(rawURL), rawURL)
	}

	require.Equal(t, "https://health.aws.amazon.com", awsBase("https://status.aws.amazon.com"))
	require.Equal(t, "http://127.0.0.1:1", awsBase("http://127.0.0.1:1"))
}

func awsConfig(url string, components ...string) *VendorStatusConfig {
	return &VendorStatusConfig{URL: url, Format: config.FormatAWS, Components: components}
}

func awsServer(t *testing.T, body string) string {
	t.Helper()

	server, _ := serveRoutes(t, map[string]route{awsEventsRoute: {http.StatusOK, "application/json;charset=utf-16", body}})

	return server.URL
}

func utf16Body(text string, order binary.AppendByteOrder, bom bool) string {
	units := utf16.Encode([]rune(text))
	out := make([]byte, 0, 2*len(units)+2)

	if bom {
		out = order.AppendUint16(out, 0xFEFF)
	}

	for _, unit := range units {
		out = order.AppendUint16(out, unit)
	}

	return string(out)
}

func TestAWSUTF16Decoding(t *testing.T) {
	t.Parallel()

	doc := readFixture(t, "aws-acme.json")

	for name, body := range map[string]string{
		"utf-16 be bom": utf16Body(doc, binary.BigEndian, true),
		"utf-16 le bom": utf16Body(doc, binary.LittleEndian, true),
		"utf-16 le":     utf16Body(doc, binary.LittleEndian, false),
		"utf-16 be":     utf16Body(doc, binary.BigEndian, false),
		"utf-8":         doc,
		"utf-8 bom":     "\xEF\xBB\xBF" + doc,
	} {
		result := run(t, awsConfig(awsServer(t, body), "acmecompute-us-east-1"))
		require.Equal(t, checkerdef.StatusDown, result.Status, name)
		require.Contains(t, outputError(result), "Increased API error rates", name)
	}
}

func TestAWSStatuses(t *testing.T) {
	t.Parallel()

	// An empty array means no open event.
	empty := awsServer(t, utf16Body("[]", binary.LittleEndian, true))
	require.Equal(t, checkerdef.StatusUp, run(t, awsConfig(empty)).Status)
	require.Equal(t, checkerdef.StatusUp, run(t, awsConfig(empty, "ec2-us-east-1")).Status)

	for status, want := range map[string]checkerdef.Status{
		`"1"`: checkerdef.StatusUp,
		`"2"`: checkerdef.StatusWarning,
		`"3"`: checkerdef.StatusDown,
		`3`:   checkerdef.StatusDown,
		`"9"`: checkerdef.StatusError,
		`"0"`: checkerdef.StatusError,
	} {
		doc := strings.Replace(readFixture(t, "aws-acme.json"), `"status": "3"`, `"status": `+status, 1)
		url := awsServer(t, utf16Body(doc, binary.BigEndian, true))

		require.Equal(t, want, run(t, awsConfig(url)).Status, status)
		require.Equal(t, want, run(t, awsConfig(url, "acmecompute-us-east-1")).Status, status)
		require.Equal(t, checkerdef.StatusUp, run(t, awsConfig(url, "other-us-east-1")).Status, status)
	}
}

func TestAWSBareRegion(t *testing.T) {
	t.Parallel()

	url := awsServer(t, readFixture(t, "aws-acme.json"))

	require.Equal(t, checkerdef.StatusDown, run(t, awsConfig(url, "us-east-1")).Status)
	require.Equal(t, checkerdef.StatusUp, run(t, awsConfig(url, "eu-west-1")).Status)
	require.Equal(t, checkerdef.StatusUp, run(t, awsConfig(url, "east-1")).Status)
	require.Equal(t, checkerdef.StatusUp, run(t, awsConfig(url, "us-east-2")).Status)
}

func TestAWSBadDocuments(t *testing.T) {
	t.Parallel()

	for name, r := range map[string]route{
		"not json":   {http.StatusOK, "text/html", "<html></html>"},
		"object":     {http.StatusOK, jsonType, `{"a": 1}`},
		"null":       {http.StatusOK, jsonType, `null`},
		"no service": {http.StatusOK, jsonType, `[{"status": "3"}]`},
		"no status":  {http.StatusOK, jsonType, `[{"service": "ec2-us-east-1"}]`},
		"http 500":   {http.StatusInternalServerError, "text/plain", "boom"},
	} {
		server, _ := serveRoutes(t, map[string]route{awsEventsRoute: r})
		require.Equal(t, checkerdef.StatusError, run(t, awsConfig(server.URL, "ec2-us-east-1")).Status, name)
	}
}

func TestAWSListingFetchesNothing(t *testing.T) {
	t.Parallel()

	outcome, err := fetchListing(t.Context(), &checkhttp.HTTPChecker{}, "https://health.aws.amazon.com", "")
	require.NoError(t, err)
	require.Equal(t, config.FormatAWS, outcome.format)
	require.Empty(t, outcome.summary.Components)
}
