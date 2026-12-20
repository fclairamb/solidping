package cli

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/urfave/cli/v3"
)

// runDepsGraph runs `sp <args>` against a fake server answering body on the
// org graph endpoint, and returns what the command printed on stdout.
// coverRun sends stdout to /dev/null, so the output assertions need this.
func runDepsGraph(t *testing.T, body string, args ...string) (string, error) {
	t.Helper()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()

	home := t.TempDir()
	t.Setenv("HOME", home)
	cfgDir := filepath.Join(home, ".config", "solidping")
	require.NoError(t, os.MkdirAll(cfgDir, 0o750))
	cfg := `{"url":"` + srv.URL + `","org":"acme","auth":{"pat":"sp_pat_test"}}`
	require.NoError(t, os.WriteFile(filepath.Join(cfgDir, "settings.json"), []byte(cfg), 0o600))

	reader, writer, err := os.Pipe()
	require.NoError(t, err)
	origOut := os.Stdout
	os.Stdout = writer
	defer func() { os.Stdout = origOut }()

	done := make(chan []byte)
	go func() {
		var buf bytes.Buffer
		_, _ = io.Copy(&buf, reader)
		done <- buf.Bytes()
	}()

	root := &cli.Command{
		Name: "sp", Flags: GetGlobalFlags(), Commands: GetCommands(),
		ExitErrHandler: func(context.Context, *cli.Command, error) {},
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	runErr := root.Run(ctx, append([]string{"sp"}, args...))

	require.NoError(t, writer.Close())

	return string(<-done), runErr
}

// TestChecksDepsGraphMermaid pins `sp checks deps graph --format mermaid`:
// it prints the flowchart rendered from the JSON graph, --status adds the
// status classes, and an unknown format is refused.
//
//nolint:paralleltest // runDepsGraph swaps the process-global stdout and HOME
func TestChecksDepsGraphMermaid(t *testing.T) {
	const parentUID = "11111111-1111-1111-1111-111111111111"
	const childUID = "22222222-2222-2222-2222-222222222222"
	graph := `{"data":{"nodes":[` +
		`{"uid":"` + parentUID + `","slug":"db","name":"Postgres","status":"down","enabled":true,"openIncident":true},` +
		`{"uid":"` + childUID + `","slug":"api","name":"API","status":"up","enabled":true}` +
		`],"edges":[{"uid":"` + childUID + `","childCheckUid":"` + childUID +
		`","parentCheckUid":"` + parentUID + `","kind":"soft"}]}}`

	tests := []struct {
		name        string
		args        []string
		wantErr     bool
		contains    []string
		notContains []string
	}{
		{
			name:        "mermaid",
			args:        []string{"checks", "deps", "graph", "--format", "mermaid"},
			contains:    []string{"flowchart TD\n", `c_db["Postgres"]`, `c_api["API"]`, "c_db -.-> c_api"},
			notContains: []string{"classDef", "CHILD"},
		},
		{
			name:     "mermaid with status and isolated checks",
			args:     []string{"checks", "deps", "graph", "--format", "mermaid", "--status", "--include-isolated"},
			contains: []string{"class c_db down", "class c_db incident"},
		},
		{
			name:     "table stays the default",
			args:     []string{"checks", "deps", "graph", "--format", "table"},
			contains: []string{"CHILD", "db", "soft"},
		},
		{
			name:    "unknown format",
			args:    []string{"checks", "deps", "graph", "--format", "dot"},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out, runErr := runDepsGraph(t, graph, tt.args...)
			if tt.wantErr {
				require.Error(t, runErr)
				require.Contains(t, out, "Unsupported format")

				return
			}
			require.NoError(t, runErr)
			for _, want := range tt.contains {
				require.Contains(t, out, want)
			}
			for _, unwanted := range tt.notContains {
				require.NotContains(t, out, unwanted)
			}
		})
	}
}

func TestMermaidFromGraphEmpty(t *testing.T) {
	t.Parallel()

	require.Contains(t, mermaidFromGraph(nil, nil, false), "flowchart TD\n")
}
