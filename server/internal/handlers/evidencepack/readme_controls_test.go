package evidencepack_test

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// The README lists, per file, the ISO 27001 Annex A controls and the SOC 2
// criteria it gives evidence for, as the docs table does (spec 2026-12-16-34).
func TestREADMEListsAnnexAAndSOC2PerFile(t *testing.T) {
	t.Parallel()

	_, readme := generate(t, newEnv(t))

	require.Contains(t, readme, "<th>ISO 27001 Annex A</th><th>SOC 2 criteria</th>")

	for _, row := range []string{
		"<td>5.30 ICT readiness, 8.16 Monitoring</td>\n<td>CC7.2, A1.1, A1.2</td>",
		"<td>5.24 to 5.27 Incident management</td>\n<td>CC7.3, CC7.4, CC7.5</td>",
		"<td>5.27 Learning from information security incidents</td>\n<td>CC7.5</td>",
		"<td>8.15 Logging</td>\n<td>CC7.2</td>",
		"<td>8.32 Change management</td>\n<td>CC8.1</td>",
		"<td>5.30 ICT readiness, 8.16 Monitoring</td>\n<td>CC7.2, A1.1</td>",
		"<td>5.18 Access rights</td>\n<td>CC6.1, CC6.2, CC6.3</td>",
		"<td>5.24 Incident management planning, 8.16 Monitoring</td>\n<td>CC7.2, CC7.3</td>",
	} {
		require.Contains(t, readme, row)
	}
}
