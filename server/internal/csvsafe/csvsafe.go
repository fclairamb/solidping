// Package csvsafe holds the spreadsheet-safety helpers shared by the CSV exports.
package csvsafe

import "strings"

// Neutralize defuses spreadsheet formula injection: a cell a spreadsheet would
// read as a formula gets a leading quote.
func Neutralize(cell string) string {
	if cell != "" && strings.ContainsRune("=+-@\t\r", rune(cell[0])) {
		return "'" + cell
	}

	return cell
}
