package testapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

// CreateSamplesRequest is the body of POST /api/v1/test/checks/samples (spec
// 2026-12-16-21): checks carrying a given first-boot sample state, for the
// E2E of the dashboard's sample rows.
type CreateSamplesRequest struct {
	// Org is the organization slug, "test" when empty.
	Org     string            `json:"org"`
	Samples []TestSampleCheck `json:"samples"`
}

// TestSampleCheck is one sample to create. An unavailable one is created
// disabled with one failing result carrying Error.
type TestSampleCheck struct {
	Slug        string         `json:"slug"`
	Name        string         `json:"name"`
	Type        string         `json:"type"`
	Config      map[string]any `json:"config"`
	SampleState string         `json:"sampleState"`
	Error       string         `json:"error"`
}

// CreatedSample is one created sample in the response.
type CreatedSample struct {
	UID         string `json:"uid"`
	Slug        string `json:"slug"`
	SampleState string `json:"sampleState"`
	Enabled     bool   `json:"enabled"`
}

// CreateSamplesResponse lists the created samples.
type CreateSamplesResponse struct {
	Data []CreatedSample `json:"data"`
}

// CreateSampleChecks creates checks carrying a given sample state. A pending
// or ok one is enabled and runs like any check; an unavailable one is disabled,
// so it has no job and never runs.
func (h *Handler) CreateSampleChecks(writer http.ResponseWriter, req *http.Request) error {
	ctx := req.Context()

	var body CreateSamplesRequest
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		return h.writeError(writer, http.StatusBadRequest, "VALIDATION_ERROR", "invalid JSON body")
	}

	orgSlug := body.Org
	if orgSlug == "" {
		orgSlug = defaultOrg
	}

	org, err := h.dbService.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil {
		return h.writeError(writer, http.StatusNotFound, "ORGANIZATION_NOT_FOUND", "organization not found")
	}

	for idx := range body.Samples {
		sample := &body.Samples[idx]
		if sample.Slug == "" || sample.Type == "" || !models.IsSampleState(sample.SampleState) {
			return h.writeError(writer, http.StatusBadRequest, "VALIDATION_ERROR",
				fmt.Sprintf("sample %d: slug, type and sampleState (pending, ok, unavailable) are required", idx))
		}
	}

	resp := CreateSamplesResponse{Data: make([]CreatedSample, 0, len(body.Samples))}

	for idx := range body.Samples {
		created, createErr := h.createSampleCheck(ctx, org.UID, &body.Samples[idx])
		if createErr != nil {
			return h.writeInternalError(writer, createErr)
		}

		resp.Data = append(resp.Data, *created)
	}

	return h.writeJSON(writer, http.StatusCreated, resp)
}

func (h *Handler) createSampleCheck(
	ctx context.Context, orgUID string, sample *TestSampleCheck,
) (*CreatedSample, error) {
	check := models.NewCheck(orgUID, sample.Slug, sample.Type)
	if sample.Name != "" {
		check.Name = &sample.Name
	}

	if sample.Config != nil {
		check.Config = sample.Config
	}

	state := sample.SampleState
	check.SampleState = &state
	check.Enabled = state != models.SampleStateUnavailable

	if err := h.dbService.CreateCheck(ctx, check); err != nil {
		return nil, fmt.Errorf("create sample check %s: %w", sample.Slug, err)
	}

	if state == models.SampleStateUnavailable {
		now := time.Now().UTC()
		status := int(models.ResultStatusDown)
		result := &models.Result{
			UID:             uuid.New().String(),
			OrganizationUID: orgUID,
			CheckUID:        check.UID,
			PeriodType:      models.PeriodTypeRaw,
			PeriodStart:     now,
			PeriodEnd:       &now,
			Status:          &status,
			Output:          models.JSONMap{checkerdef.OutputKeyError: sample.Error},
		}

		if err := h.dbService.CreateResult(ctx, result); err != nil {
			return nil, fmt.Errorf("create sample result %s: %w", sample.Slug, err)
		}
	}

	return &CreatedSample{UID: check.UID, Slug: sample.Slug, SampleState: state, Enabled: check.Enabled}, nil
}
