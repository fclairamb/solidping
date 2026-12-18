package checks

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// The document parser and the source label of spec 2026-12-17-32, on the
// shapes the service tests do not reach.

func TestParseTemplateDocumentShapes(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	v1, err := parseTemplateDocument([]byte(`{"version": 1, "_secretsStripped": true, "organization": "acme",
		"template": {"hash": "x", "name": "From v1"},
		"checks": [{"slug": "kc", "type": "http", "period": "00:05:00", "enabled": true,
		"config": {"url": "https://www.acme.com"}, "labels": {"team": "sso"}, "group": "Core"}]}`))
	r.NoError(err)
	r.Equal("http", v1.entry.Type)
	r.Nil(v1.entry.Labels, "the labels never travel")
	r.Empty(v1.entry.Group)
	r.Equal("From v1", v1.meta.Name)
	r.Equal("acme", v1.organization)

	hash, err := exportCheckTemplateHash(&v1.entry)
	r.NoError(err)
	r.NotEmpty(hash)

	for name, body := range map[string]string{
		"empty":          "  ",
		"broken yaml":    "version: [",
		"not an object":  "[1, 2]",
		"version 3":      `{"version": 3, "checks": []}`,
		"v1 unknown":     `{"version": 1, "checks": [], "surprise": 1}`,
		"no type":        `{"version": 2, "checks": [{"slug": "kc", "config": {}}]}`,
		"bad duration":   `{"version": 2, "checks": [{"slug": "kc", "type": "http", "confirmationPeriod": "soon"}]}`,
		"v1 two entries": `{"version": 1, "checks": [{"slug": "a", "type": "http"}, {"slug": "b", "type": "http"}]}`,
	} {
		_, parseErr := parseTemplateDocument([]byte(body))
		r.ErrorIs(parseErr, ErrTemplateDocumentInvalid, name)
	}

	_, err = exportCheckTemplateHash(&ExportCheck{Type: "http", Period: "soon"})
	r.ErrorIs(err, ErrTemplateDocumentInvalid)

	badPeriod := `{"version": 2, "checks": [{"slug": "kc", "type": "http", "period": "soon"}]}`
	_, err = resolveDocumentBytes([]byte(badPeriod), "")
	r.ErrorIs(err, ErrTemplateDocumentInvalid)
}

func TestTemplateSourceLabelValueShapes(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	r.Equal(TemplateSourceDocument, templateSourceLabelValue(""))
	r.Equal(TemplateSourceDocument, templateSourceLabelValue("acme/kc"))
	r.Equal(TemplateSourceDocument, templateSourceLabelValue("https://%zz/x"))
	r.Equal(TemplateSourceDocument, templateSourceLabelValue("file:///etc/passwd"))

	longHost := "https://" + strings.Repeat("h", 190) + ".acme.com/api/v1/orgs/acme/check-templates/kc"
	r.Equal("https://"+strings.Repeat("h", 190)+".acme.com", templateSourceLabelValue(longHost))

	for _, path := range []string{
		"/other", "/api/v1/orgs/acme", "/api/v1/orgs//check-templates/kc",
		"/api/v1/orgs/acme/checks/kc", "/api/v1/orgs/acme/check-templates/",
	} {
		_, _, ok := sharedTemplatePath(path)
		r.False(ok, path)
	}

	r.Equal([]byte(`{"a":1}`), documentBody(json.RawMessage(` {"a":1} `)))
	r.Equal([]byte("version: 2"), documentBody(json.RawMessage(`"version: 2"`)))
	r.False(hasDocument(json.RawMessage(`null`)))
	r.False(hasDocument(nil))
	r.True(isTrue(new(true)))
	r.False(isTrue(nil))
}
