package evidencepack_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/audit"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/handlers/evidencepack"
)

type packRetention struct {
	Days         int     `json:"days"`
	Source       string  `json:"source"`
	KeptForever  bool    `json:"keptForever"`
	Horizon      *string `json:"horizon"`
	CoversPeriod bool    `json:"coversPeriod"`
}

func generate(t *testing.T, e *env) (packRetention, string) {
	t.Helper()

	rec := httptest.NewRecorder()
	require.NoError(t, evidencepack.NewHandler(e.svc, &config.Config{}).Get(rec, e.request(t, validQuery, e.admin)))
	require.Equal(t, http.StatusOK, rec.Code)

	files := unzipAll(t, rec.Body.Bytes())

	var manifest struct {
		AuditRetention packRetention `json:"auditRetention"`
	}
	require.NoError(t, json.Unmarshal([]byte(files["manifest.json"]), &manifest))

	return manifest.AuditRetention, files["README.html"]
}

// The manifest states the retention at generation time (spec 2026-12-16-32)
// and the README warns only when part of the period was already deleted.
func TestManifestStatesTheAuditRetention(t *testing.T) {
	t.Parallel()

	t.Run("the organization keeps the whole period", func(t *testing.T) {
		t.Parallel()

		e := newEnv(t)
		e.svc.WithConfig(&config.Config{Audit: config.AuditConfig{RetentionDays: 365, RetentionMaxDays: 1095}})
		require.NoError(t, e.db.SetOrgParameter(t.Context(), e.org.UID, audit.ParamKeyRetentionDays, 1095, false))

		retention, readme := generate(t, e)
		require.Equal(t, 1095, retention.Days)
		require.Equal(t, "organization", retention.Source)
		require.False(t, retention.KeptForever)
		require.NotNil(t, retention.Horizon)
		require.True(t, retention.CoversPeriod)
		require.NotContains(t, readme, "audit-retention-warning")
		require.Contains(t, readme, "org.audit_retention.changed", "the README says where a change is recorded")
	})

	t.Run("part of the period is already deleted", func(t *testing.T) {
		t.Parallel()

		e := newEnv(t)
		e.svc.WithConfig(&config.Config{Audit: config.AuditConfig{RetentionDays: 30, RetentionMaxDays: 1095}})

		retention, readme := generate(t, e)
		require.Equal(t, 30, retention.Days)
		require.Equal(t, "server", retention.Source)
		require.False(t, retention.CoversPeriod)
		require.Contains(t, readme, "audit-retention-warning")
		require.Contains(t, readme, "has already been deleted")
	})

	t.Run("kept for ever", func(t *testing.T) {
		t.Parallel()

		e := newEnv(t)
		e.svc.WithConfig(&config.Config{Audit: config.AuditConfig{RetentionDays: 0}})

		retention, readme := generate(t, e)
		require.True(t, retention.KeptForever)
		require.Nil(t, retention.Horizon)
		require.True(t, retention.CoversPeriod)
		require.Contains(t, readme, "keeps audit events for ever")
	})
}
