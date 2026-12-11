package review_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/scheduling/review"
)

var errBoom = errors.New("boom")

type memStore struct {
	entries map[string]*models.JSONMap
	err     error
}

func (m *memStore) GetStateEntry(_ context.Context, _ *string, key string) (*models.StateEntry, error) {
	if m.err != nil {
		return nil, m.err
	}

	value, ok := m.entries[key]
	if !ok {
		return nil, nil //nolint:nilnil // mirrors db.Service: not found is not an error
	}

	return &models.StateEntry{Key: key, Value: value}, nil
}

func (m *memStore) SetStateEntry(
	_ context.Context, _ *string, key string, value *models.JSONMap, _ *time.Duration,
) error {
	if m.err != nil {
		return m.err
	}

	m.entries[key] = value

	return nil
}

func TestSaveAndLoadLast(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	store := &memStore{entries: map[string]*models.JSONMap{}}

	last, err := review.LoadLast(ctx, store)
	r.NoError(err)
	r.Nil(last, "no review ran yet")

	at := time.Date(2026, 12, 11, 3, 0, 0, 0, time.UTC)
	report := &review.Report{At: at, Sizing: []review.RegionSizing{
		{Region: "eu", Verdict: review.VerdictAdd, AdviceCode: review.AdviceAddWorker, Advice: "add a worker"},
		{Region: "", Verdict: review.VerdictOK, AdviceCode: review.AdviceOK, Advice: "fine"},
	}}
	r.NoError(review.SaveLast(ctx, store, report))
	r.Contains(store.entries, review.LastStateKey)

	last, err = review.LoadLast(ctx, store)
	r.NoError(err)
	r.NotNil(last)
	r.True(at.Equal(last.At))
	r.Equal([]review.LastRegion{
		{Region: "eu", Verdict: review.VerdictAdd, AdviceCode: review.AdviceAddWorker, Advice: "add a worker"},
		{Region: "", Verdict: review.VerdictOK, AdviceCode: review.AdviceOK, Advice: "fine"},
	}, last.Regions)
}

func TestSaveAndLoadLastErrors(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	store := &memStore{entries: map[string]*models.JSONMap{}, err: errBoom}

	r.ErrorContains(review.SaveLast(ctx, store, &review.Report{}), "boom")

	_, err := review.LoadLast(ctx, store)
	r.ErrorContains(err, "boom")

	store.err = nil
	store.entries[review.LastStateKey] = &models.JSONMap{"regions": "not a list"}

	_, err = review.LoadLast(ctx, store)
	r.ErrorContains(err, "decode last review")
}
