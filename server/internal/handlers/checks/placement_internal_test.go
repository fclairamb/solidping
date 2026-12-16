package checks

import (
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestPlacementRuleOf pins the machine-readable rule behind each placement
// error. The strings are a wire contract consumed by the dashboard
// A sentinel for "some error that is not a placement rejection".
var errPlacementUnrelated = errors.New("unrelated")

// (`checks:validation.placement.<rule>`), so renaming one breaks localization.
// errRegionCountOutOfRange is deliberately without a rule: its message embeds
// regions.MaxAutoRegionCount, so clients keep the server sentence.
func TestPlacementRuleOf(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		err  error
		want string
	}{
		{name: "invalidPlacement", err: errInvalidPlacement, want: "invalidPlacement"},
		{name: "regionPoolPrivate", err: errRegionPoolPrivate, want: "regionPoolPrivate"},
		{name: "regionsWithAutoPlacement", err: errRegionsWithAutoPlacement, want: "regionsWithAutoPlacement"},
		{name: "autoFieldsOnPinned", err: errAutoFieldsOnPinned, want: "autoFieldsOnPinned"},
		{name: "regionPoolUnknown", err: errRegionPoolUnknown, want: "regionPoolUnknown"},
		{name: "noEligibleRegion", err: errNoEligibleRegion, want: "noEligibleRegion"},
		{name: "regionNoICMP", err: errNoICMPRegion, want: "regionNoICMP"},
		{name: "privateRegionAuto", err: errPrivateRegionAuto, want: "privateRegionAuto"},
		{
			name: "regionCountOutOfRange deliberately carries no rule",
			err:  errRegionCountOutOfRange,
			want: "",
		},
		{
			name: "a wrapped placement error keeps its rule",
			err:  fmt.Errorf("wrapped: %w", errNoEligibleRegion),
			want: "noEligibleRegion",
		},
		{name: "an unrelated error carries no rule", err: errPlacementUnrelated, want: ""},
		{name: "nil carries no rule", err: nil, want: ""},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			require.Equal(t, testCase.want, placementRuleOf(testCase.err))
		})
	}
}
