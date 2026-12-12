package models

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestResourceSelectorValidate(t *testing.T) {
	t.Parallel()

	manyLabels := make(map[string]string, SectionSelectorMaxLabels+1)
	for i := range SectionSelectorMaxLabels + 1 {
		manyLabels[fmt.Sprintf("key%d", i)] = "v"
	}

	checks := func(n int) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = fmt.Sprintf("check-%d", i)
		}

		return out
	}

	tests := []struct {
		name     string
		selector *ResourceSelector
		want     error
	}{
		{"nil", nil, ErrResourceSelectorEmpty},
		{"empty", &ResourceSelector{}, ErrResourceSelectorEmpty},
		{"empty check list", &ResourceSelector{CheckUIDs: []string{}}, ErrResourceSelectorEmpty},
		{"empty labels", &ResourceSelector{Labels: map[string]string{}}, ErrSelectorLabelsEmpty},
		{
			"both", &ResourceSelector{Labels: map[string]string{"a": "b"}, CheckUIDs: []string{"x"}},
			ErrResourceSelectorAmbiguous,
		},
		{"labels", &ResourceSelector{Labels: map[string]string{"tier": "core"}}, nil},
		{"too many labels", &ResourceSelector{Labels: manyLabels}, ErrSelectorTooManyLabels},
		{"bad key", &ResourceSelector{Labels: map[string]string{"Bad Key": "v"}}, ErrSelectorLabelKeyInvalid},
		{"empty value", &ResourceSelector{Labels: map[string]string{"tier": ""}}, ErrSelectorLabelValueInvalid},
		{
			"long value",
			&ResourceSelector{Labels: map[string]string{"tier": strings.Repeat("x", SectionSelectorMaxValueLen+1)}},
			ErrSelectorLabelValueInvalid,
		},
		{"one check", &ResourceSelector{CheckUIDs: checks(1)}, nil},
		{"200 checks", &ResourceSelector{CheckUIDs: checks(ResourceSelectorMaxChecks)}, nil},
		{"201 checks", &ResourceSelector{CheckUIDs: checks(ResourceSelectorMaxChecks + 1)}, ErrResourceSelectorTooManyChecks},
		{"duplicate", &ResourceSelector{CheckUIDs: []string{"a", "b", "a"}}, ErrResourceSelectorDuplicateCheck},
		{"blank entry", &ResourceSelector{CheckUIDs: []string{"a", ""}}, ErrResourceSelectorEmpty},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			err := tc.selector.Validate()
			if tc.want == nil {
				require.NoError(t, err)

				return
			}

			require.ErrorIs(t, err, tc.want)
		})
	}
}

func TestSectionSelectorSharesTheLabelRules(t *testing.T) {
	t.Parallel()

	require.ErrorIs(t, (&SectionSelector{Labels: map[string]string{"Bad Key": "v"}}).Validate(),
		ErrSelectorLabelKeyInvalid)
	require.ErrorIs(t, (&SectionSelector{Labels: map[string]string{}}).Validate(), ErrSelectorLabelsEmpty)
	require.NoError(t, (&SectionSelector{Labels: map[string]string{"env": "prod"}}).Validate())
}

func TestResourceSelectorFilterAndEqual(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	labels := &ResourceSelector{Labels: map[string]string{"tier": "core"}}
	filter := labels.Filter()
	r.NotNil(filter)
	r.Equal(map[string]string{"tier": "core"}, filter.Labels)
	r.Nil(filter.Internal, "internal checks never match a label aggregate")

	r.Nil((&ResourceSelector{CheckUIDs: []string{"a"}}).Filter())

	var nilSelector *ResourceSelector
	r.Nil(nilSelector.Filter())

	r.True(nilSelector.Equal(nil))
	r.False(nilSelector.Equal(labels))
	r.False(labels.Equal(nil))
	r.True(labels.Equal(&ResourceSelector{Labels: map[string]string{"tier": "core"}}))
	r.False(labels.Equal(&ResourceSelector{Labels: map[string]string{"tier": "edge"}}))
	r.False(labels.Equal(&ResourceSelector{CheckUIDs: []string{"a"}}))

	picked := &ResourceSelector{CheckUIDs: []string{"a", "b"}}
	r.True(picked.Equal(&ResourceSelector{CheckUIDs: []string{"b", "a"}}), "order does not matter")
	r.False(picked.Equal(&ResourceSelector{CheckUIDs: []string{"a", "c"}}))
	r.False(picked.Equal(&ResourceSelector{CheckUIDs: []string{"a"}}))
	r.False((&ResourceSelector{CheckUIDs: []string{"a", "a"}}).Equal(&ResourceSelector{CheckUIDs: []string{"a", "b"}}))

	resource := NewStatusPageAggregateResource("section", picked, 3)
	r.True(resource.IsAggregate())
	r.False(resource.IsGroup())
	r.Nil(resource.CheckUID)
	r.Equal(3, resource.Position)
	r.False(NewStatusPageResource("section", "check", 0).IsAggregate())
}

func TestRefreshIntervalDefaults(t *testing.T) {
	t.Parallel()

	page := NewStatusPage("org", "Name", "slug")
	if page.RefreshIntervalSeconds != DefaultRefreshIntervalSeconds {
		t.Fatalf("default = %d", page.RefreshIntervalSeconds)
	}

	for _, ok := range StatusPageRefreshIntervals {
		if !IsValidRefreshInterval(ok) {
			t.Fatalf("%d should be valid", ok)
		}
	}

	if IsValidRefreshInterval(45) || IsValidRefreshInterval(-1) {
		t.Fatal("45 and -1 must be invalid")
	}
}
