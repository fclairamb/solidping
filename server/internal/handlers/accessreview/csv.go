package accessreview

import (
	"encoding/csv"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/fclairamb/solidping/server/internal/csvsafe"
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
	return writeCSV(out, rows, nil, false)
}

// WriteCSVWithReview is WriteCSV plus two trailing columns, last_review_at and
// last_review_by, repeating the latest completed review on every line (empty
// when there is none). The evidence pack uses it so the file alone shows when
// the access was last reviewed, and by whom.
func WriteCSVWithReview(out io.Writer, rows []*Row, last *LastReview) error {
	return writeCSV(out, rows, last, true)
}

func writeCSV(out io.Writer, rows []*Row, last *LastReview, withReview bool) error {
	writer := csv.NewWriter(out)

	header := csvHeader
	if withReview {
		header = append(slices.Clone(csvHeader), "last_review_at", "last_review_by")
	}

	reviewAt, reviewBy := "", ""
	if last != nil {
		reviewAt = formatTime(&last.CompletedAt)

		if last.CompletedBy != nil {
			reviewBy = last.CompletedBy.Email
		}
	}

	if err := writer.Write(header); err != nil {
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

		if withReview {
			record = append(record, reviewAt, reviewBy)
		}

		for i, cell := range record {
			record[i] = csvsafe.Neutralize(cell)
		}

		if err := writer.Write(record); err != nil {
			return err //nolint:wrapcheck // the writer's error is the answer
		}
	}

	writer.Flush()

	return writer.Error() //nolint:wrapcheck // the writer's error is the answer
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
