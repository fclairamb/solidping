package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"
)

// A stack is what an operator installs: the monitoring tool, plus its database
// server when it uses one. Its cost is the sum of its containers.
type stack struct {
	// Name as given on the command line, with its @image when there is one.
	Name string
	tool tool
	db   database
	// image overrides the default image of the tool.
	image string
}

const (
	toolSolidPing  = "solidping"
	toolUptimeKuma = "uptime-kuma"
)

// tool is the part of a stack that differs between the two products.
type tool interface {
	// app describes the application container, which talks to dbHost when db is
	// a server.
	app(name, image string, db database, dbHost string) *containerSpec
	// ready reports whether the application answers.
	ready(ctx context.Context, baseURL string) bool
	// seed creates the first account, then the monitors, the way the product's
	// own clients do, with the product's own defaults.
	seed(ctx context.Context, baseURL string, urls []string, interval time.Duration) error
	// storedQuery counts the successful results stored for the monitors.
	storedQuery() string
	// sqlitePath is the database file inside the application container.
	sqlitePath() string
}

// database is one of the engines a stack stores its results in.
type database string

const (
	dbSQLite   database = "sqlite"
	dbPostgres database = "postgres"
	dbMariaDB  database = "mariadb"
)

// dbPassword protects throwaway databases on a private Docker network.
const dbPassword = "bench"

const dbName = "bench"

var errUnknownStack = errors.New("unknown stack")

// stackNames are the four shipped combinations. MariaDB is not an option of
// SolidPing, nor PostgreSQL one of Uptime Kuma: the external-database round
// compares what each product supports.
func stackNames() []string {
	return []string{"solidping-sqlite", "uptime-kuma-sqlite", "solidping-postgres", "uptime-kuma-mariadb"}
}

// parseStack reads `<tool>-<db>` or `<tool>-<db>@<image>`. The second form
// compares two builds of one tool.
func parseStack(value string) (stack, error) {
	base, image, _ := strings.Cut(value, "@")
	if !slices.Contains(stackNames(), base) {
		return stack{}, fmt.Errorf("%w %q, expected one of %s, with an optional @image",
			errUnknownStack, value, strings.Join(stackNames(), ", "))
	}

	out := stack{Name: value, image: image, tool: solidPing{}}

	name, isKuma := strings.CutPrefix(base, toolUptimeKuma+"-")
	if isKuma {
		out.tool = uptimeKuma{}
	} else {
		name = strings.TrimPrefix(base, toolSolidPing+"-")
	}

	out.db = database(name)

	return out, nil
}

// images are the versions under test.
type images struct {
	SolidPing  string
	UptimeKuma string
	Postgres   string
	MariaDB    string
}

func (s *stack) appImage(img *images) string {
	if s.image != "" {
		return s.image
	}

	if _, isKuma := s.tool.(uptimeKuma); isKuma {
		return img.UptimeKuma
	}

	return img.SolidPing
}

func (s *stack) dbImage(img *images) string {
	switch s.db {
	case dbPostgres:
		return img.Postgres
	case dbMariaDB:
		return img.MariaDB
	case dbSQLite:
	}

	return ""
}

// dbContainer describes the database server, nil with SQLite. Both engines run
// the untouched configuration of their official image.
func (s *stack) dbContainer(name, image string, diagnose bool) *containerSpec {
	switch s.db {
	case dbPostgres:
		spec := &containerSpec{name: name, image: image, env: []string{
			"POSTGRES_USER=" + dbName, "POSTGRES_PASSWORD=" + dbPassword, "POSTGRES_DB=" + dbName,
		}}

		if diagnose {
			spec.command = []string{"-c", "shared_preload_libraries=pg_stat_statements"}
		}

		return spec
	case dbMariaDB:
		return &containerSpec{name: name, image: image, env: []string{
			"MARIADB_USER=" + dbName, "MARIADB_PASSWORD=" + dbPassword, "MARIADB_DATABASE=" + dbName,
			"MARIADB_ROOT_PASSWORD=" + dbPassword,
		}}
	case dbSQLite:
	}

	return nil
}

// dbQuery runs one SQL statement in the database container, tab separated.
func (s *stack) dbQuery(ctx context.Context, container, statement string) (string, error) {
	if s.db == dbPostgres {
		return docker(ctx, "exec", container, "psql", "-U", dbName, "-d", dbName, "-tA", "-F", "\t", "-c", statement)
	}

	return docker(ctx, "exec", container, "mariadb", "-u"+dbName, "-p"+dbPassword, dbName, "-N", "-B", "-e", statement)
}

// dbReady reports whether the server accepts connections over TCP. Both images
// first start a temporary server that listens on the socket only.
func (s *stack) dbReady(ctx context.Context, container string) bool {
	if s.db == dbPostgres {
		_, err := docker(ctx, "exec", container, "pg_isready", "-h", "127.0.0.1", "-U", dbName, "-d", dbName)

		return err == nil
	}

	_, err := docker(ctx, "exec", container,
		"mariadb", "-h127.0.0.1", "-u"+dbName, "-p"+dbPassword, dbName, "-e", "SELECT 1")

	return err == nil
}

// sizeQuery is the size of the whole database, in bytes.
func (s *stack) sizeQuery() string {
	if s.db == dbPostgres {
		return "SELECT pg_database_size(current_database())"
	}

	return "SELECT SUM(data_length + index_length) FROM information_schema.tables WHERE table_schema = DATABASE()"
}

// waitUntil polls a condition until it holds.
func waitUntil(ctx context.Context, what string, timeout time.Duration, ready func() bool) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	for !ready() {
		select {
		case <-ctx.Done():
			return fmt.Errorf("waiting for %s: %w", what, ctx.Err())
		case <-time.After(250 * time.Millisecond):
		}
	}

	return nil
}

func answersOK(ctx context.Context, url string) bool {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, http.NoBody)
	if err != nil {
		return false
	}

	resp, err := localHTTP().Do(req)
	if err != nil {
		return false
	}

	_ = resp.Body.Close()

	return resp.StatusCode == http.StatusOK
}

// localHTTP talks to the published loopback ports: no proxy.
func localHTTP() *http.Client {
	return &http.Client{Timeout: 5 * time.Minute, Transport: &http.Transport{DisableKeepAlives: true}}
}
