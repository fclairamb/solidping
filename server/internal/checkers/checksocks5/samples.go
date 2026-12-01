package checksocks5

import (
	"time"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
)

// GetSampleConfigs returns sample SOCKS5 check configurations. A proxy is by
// nature a private resource, so the sample is a template on localhost, never
// seeded on install (no SeedOnInstall), and withheld from the Test and Demo
// catalogs, which seed every sample they get.
func (c *SOCKS5Checker) GetSampleConfigs(opts *checkerdef.ListSampleOptions) []checkerdef.CheckSpec {
	if opts != nil && opts.Type != checkerdef.Default {
		return nil
	}

	return []checkerdef.CheckSpec{
		{
			Name:   "Local SOCKS5 proxy",
			Slug:   "socks5-localhost",
			Period: 5 * time.Minute,
			Config: (&SOCKS5Config{
				Host: "localhost",
				Port: 1080,
				// A public IP rather than a hostname: Cloudflare answers HTTPS on
				// 1.1.1.1, so the tunnel is proven without a DNS lookup.
				TestTarget: "1.1.1.1:443",
			}).GetConfig(),
		},
	}
}
