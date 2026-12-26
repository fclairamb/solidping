package checkerdef_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
)

func TestNameserver(t *testing.T) {
	t.Parallel()

	tests := []struct {
		in      string
		want    string
		refused bool
	}{
		{in: "", want: ""},
		{in: "192.0.2.1", want: "192.0.2.1:53"},
		{in: " 192.0.2.1 ", want: "192.0.2.1:53"},
		{in: "192.0.2.1:5353", want: "192.0.2.1:5353"},
		{in: "dns.acme.com", want: "dns.acme.com:53"},
		{in: "dns.acme.com:5353", want: "dns.acme.com:5353"},
		{in: "2001:db8::1", want: "[2001:db8::1]:53"},
		{in: "[2001:db8::1]", want: "[2001:db8::1]:53"},
		{in: "[2001:db8::1]:5353", want: "[2001:db8::1]:5353"},
		{in: "192.0.2.1:", want: "192.0.2.1:", refused: true},
		{in: "192.0.2.1:99999", want: "192.0.2.1:99999", refused: true},
		{in: ":53", want: ":53", refused: true},
		{in: "https://dns.acme.com/dns-query", want: "https://dns.acme.com/dns-query", refused: true},
		{in: "dns.acme.com/query", want: "dns.acme.com/query:53", refused: true},
	}

	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			t.Parallel()

			r := require.New(t)
			got := checkerdef.WithDefaultDNSPort(tt.in)
			r.Equal(tt.want, got)
			r.Equal(got, checkerdef.WithDefaultDNSPort(got), "must be idempotent")

			err := checkerdef.ValidateNameserver(tt.in)
			if tt.refused {
				r.ErrorContains(err, "nameserver: must be a server address")
			} else {
				r.NoError(err)
			}
		})
	}
}
