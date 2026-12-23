package datakey

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// sealCallSite matches the calls that seal a value under a data key.
var sealCallSite = regexp.MustCompile(
	`\.EncryptForOrg\(|[sS]ealer\.Seal\(|[jJ]obSecrets\.Seal\(|\.system\.Seal\(`)

// knownSealers maps every production file that seals a value under a data key
// to the locations (Locations()) it writes to. A new sealing call site in a file
// that is not listed fails the test below: add the location it writes to
// Locations() so `rotate-data-keys` re-encrypts it, then list the file here.
func knownSealers() map[string][]string {
	return map[string][]string{
		// The primitives.
		"internal/crypto/credentials/system_sealer.go": nil,
		// Org data key.
		"internal/crypto/credentials/conn_settings.go": {"integrations.settings_private"},
		"internal/crypto/credentials/contact_value.go": {"user_contacts.value_private"},
		"internal/credmigrate/credmigrate.go":          {"checks.config_private", "integrations.settings_private", "user_contacts.value_private"},
		"internal/credmigrate/pushover.go":             {"integrations.settings_private"},
		"internal/credmigrate/reconcile.go":            {"integrations.settings_private"},
		"internal/handlers/checks/service.go":          {"checks.config_private", "check_jobs.config_private"},
		"internal/handlers/statussubscribers/channels.go": {
			"status_page_subscriber.endpoint_private",
		},
		"internal/jobs/jobtypes/job_notification.go": {"integrations.settings_private"},
		// Org or system data key, by the job's organization.
		"internal/crypto/credentials/job_secrets.go": {"jobs.config", "device_auth_requests.token_value"},
		"internal/handlers/auth/service.go":          {"jobs.config"},
		"internal/handlers/auth/device_token_seal.go": {
			"device_auth_requests.token_value",
		},
		// System data key.
		"internal/handlers/auth/totp_secret_seal.go": {"users.totp_secret"},
		"internal/db/sysparamseal/sysparamseal.go":   {"parameters.value"},
		"internal/db/sysparamseal/orgparams.go":      {"parameters.value"},
		"internal/db/sysparamseal/appsettings.go":    {"app_settings.value"},
		"internal/db/sysparamseal/signing_keys.go":   {"signing_keys.secret"},
		"internal/db/sysparamseal/tlsstorage.go":     {"tls_storage.value"},
	}
}

func TestEverySealCallSiteHasALocation(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	kinds := map[string]bool{}
	for _, loc := range Locations() {
		kinds[loc.Kind] = true
	}

	root := filepath.Join("..", "..", "..") // server/

	var found []string

	err := filepath.WalkDir(filepath.Join(root, "internal"), func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}

		if entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}

		content, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}

		if sealCallSite.Match(content) {
			rel, relErr := filepath.Rel(root, path)
			if relErr != nil {
				return relErr
			}

			found = append(found, filepath.ToSlash(rel))
		}

		return nil
	})
	r.NoError(err)

	sort.Strings(found)

	known := make([]string, 0, len(knownSealers()))
	for file := range knownSealers() {
		known = append(known, file)
	}

	sort.Strings(known)

	r.Equal(known, found, "a file seals values under a data key: give it a location in Locations() "+
		"(so rotate-data-keys re-encrypts it) and list it in knownSealers")

	for file, locations := range knownSealers() {
		for _, kind := range locations {
			r.True(kinds[kind], "%s writes %s, which is not a rotated location", file, kind)
		}
	}
}

// Every location is listed in the docs the operator reads.
func TestLocationsAreDocumented(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	doc, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "web", "docs", "docs", "configuration", "security.md"))
	r.NoError(err)

	for _, loc := range Locations() {
		r.Contains(string(doc), loc.Kind, "security.md lists every location rotate-data-keys walks")
	}
}
