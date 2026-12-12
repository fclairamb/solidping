package config

import (
	"time"
)

// BackdatePolicyForTest makes the published policy snapshot look age old.
func (c *Config) BackdatePolicyForTest(age time.Duration) {
	c.policy.loadedAt.Store(time.Now().Add(-age).UnixNano())
}
