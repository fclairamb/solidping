package cli

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/fclairamb/solidping/server/internal/handlers/checks"
	"github.com/fclairamb/solidping/server/internal/handlers/checks/exporters"
)

// exportFormatGatus is the `sp checks export --format` value that writes a
// Gatus config.yaml instead of a SolidPing export document (issue 1303).
const exportFormatGatus = "gatus"

// renderGatusExport converts a SolidPing export document into a commented
// Gatus config.yaml. What did not map is listed in the file's header and
// counted on stderr, so stdout stays a clean config.
func renderGatusExport(raw json.RawMessage) ([]byte, error) {
	var doc checks.ExportDocument
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("parse export document: %w", err)
	}

	res, err := exporters.ToGatus(&doc)
	if err != nil {
		return nil, fmt.Errorf("convert to gatus: %w", err)
	}

	rendered, err := exporters.RenderGatusYAML(res, doc.Organization)
	if err != nil {
		return nil, fmt.Errorf("render gatus config: %w", err)
	}

	if len(res.Warnings) > 0 {
		_, _ = fmt.Fprintf(os.Stderr,
			"%d item(s) were not exported as-is to Gatus: see the comments at the top of the file\n",
			len(res.Warnings))
	}

	return rendered, nil
}
