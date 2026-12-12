package app

import "net/http"

const (
	// installScriptPath is the address people type: https://solidping.io/install.sh.
	installScriptPath = "/install.sh"

	// installScriptTarget is where the installer is actually published. It is
	// never served from here: the script changes without a SolidPing release.
	installScriptTarget = "https://pkg.solidping.io/install.sh"
)

// serveInstallScript redirects /install.sh to the installer published next to
// the signed package repositories. It is a 302 (the target may move) and is
// registered on the main router only: a custom status-page domain never reaches
// it and answers like for any unknown path.
func (s *Server) serveInstallScript(writer http.ResponseWriter, req *http.Request) error {
	writer.Header().Set("Cache-Control", "public, max-age=300")
	http.Redirect(writer, req, installScriptTarget, http.StatusFound)

	return nil
}
