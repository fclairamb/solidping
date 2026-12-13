package accessreview

import (
	"encoding/csv"
	"io"
	"strconv"
	"strings"
	"time"
)

// csvHeader is the column list of the CSV export.
//
//nolint:gochecknoglobals // Effectively a constant table; Go has no const slices.
var csvHeader = []string{
	"email", "name", "role", "sign_in_methods", "two_factor", "totp", "passkeys",
	"joined_at", "last_sign_in_at", "last_active_at", "active_tokens", "tokens_last_used_at",
	"active_oauth_grants", "oauth_last_used_at", "invited_by",
}

// WriteCSV writes the report rows as CSV: a header line, then one line per
// member, times in RFC 3339 UTC.
func WriteCSV(out io.Writer, rows []*Row) error {
	writer := csv.NewWriter(out)

	if err := writer.Write(csvHeader); err != nil {
		return err //nolint:wrapcheck // the writer's error is the answer
	}

	for _, row := range rows {
		invitedBy := ""
		if row.InvitedBy != nil {
			invitedBy = row.InvitedBy.Email
		}

		record := []string{
			row.Email, row.Name, row.Role, strings.Join(row.SignInMethods, ";"),
			yesNo(row.TwoFactor.Enabled), yesNo(row.TwoFactor.TOTP), strconv.Itoa(row.TwoFactor.Passkeys),
			formatTime(&row.JoinedAt), formatTime(row.LastSignInAt), formatTime(row.LastActiveAt),
			strconv.Itoa(row.Tokens.Active), formatTime(row.Tokens.LastUsedAt),
			strconv.Itoa(row.OAuthGrants.Active), formatTime(row.OAuthGrants.LastUsedAt),
			invitedBy,
		}

		for i, cell := range record {
			record[i] = neutralize(cell)
		}

		if err := writer.Write(record); err != nil {
			return err //nolint:wrapcheck // the writer's error is the answer
		}
	}

	writer.Flush()

	return writer.Error() //nolint:wrapcheck // the writer's error is the answer
}

// neutralize defuses spreadsheet formula injection: a cell a spreadsheet would
// read as a formula gets a leading quote.
func neutralize(cell string) string {
	if cell != "" && strings.ContainsRune("=+-@\t\r", rune(cell[0])) {
		return "'" + cell
	}

	return cell
}

func yesNo(value bool) string {
	if value {
		return "yes"
	}

	return "no"
}

func formatTime(value *time.Time) string {
	if value == nil {
		return ""
	}

	return value.UTC().Format(time.RFC3339)
}
