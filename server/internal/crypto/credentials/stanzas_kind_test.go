package credentials

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestStanzasKind: age refuses a header without stanzas before stanzasKind
// sees it; the guard still refuses an empty list rather than return no kind.
func TestStanzasKind(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		stanzas  []string
		want     Kind
		wantFail bool
	}{
		{name: "classic", stanzas: []string{stanzaTypeClassic, stanzaTypeClassic}, want: KindClassic},
		{name: "hybrid", stanzas: []string{stanzaTypeHybrid}, want: KindHybrid},
		{name: "none", stanzas: nil, wantFail: true},
		{name: "unknown", stanzas: []string{"scrypt"}, wantFail: true},
		{name: "mixed", stanzas: []string{stanzaTypeHybrid, stanzaTypeClassic}, wantFail: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			kind, err := stanzasKind(tt.stanzas)
			if tt.wantFail {
				require.ErrorIs(t, err, ErrSealedCiphertextHeader)

				return
			}

			require.NoError(t, err)
			require.Equal(t, tt.want, kind)
		})
	}
}
