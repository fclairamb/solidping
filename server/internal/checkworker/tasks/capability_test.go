package tasks

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRegisterCapability(t *testing.T) {
	t.Parallel()

	RegisterCapability("test-extra")
	RegisterCapability("test-extra")

	count := 0

	for _, name := range Capabilities() {
		if name == "test-extra" {
			count++
		}
	}

	require.Equal(t, 1, count, "reported once")
}
