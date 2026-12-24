package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/moby/moby/api/types/container"
	"github.com/stretchr/testify/require"
)

func TestParseOptions(t *testing.T) {
	t.Parallel()

	_, err := parseOptions(nil)
	require.NoError(t, err)

	for _, args := range [][]string{
		{"-interval", "5s"},
		{"-reps", "0"},
		{"-interval", "60s", "-window", "90s"},
		{"-interval", "60s", "-window", "30s"},
	} {
		_, err := parseOptions(args)
		require.ErrorIs(t, err, errUsage, "%v", args)
	}
}

func TestParsePlan(t *testing.T) {
	t.Parallel()

	stacks, counts, err := parsePlan("solidping-sqlite@acme/solidping:next, uptime-kuma-mariadb", "0,500")
	require.NoError(t, err)
	require.Equal(t, []int{0, 500}, counts)

	img := &images{SolidPing: "solidping", UptimeKuma: "kuma", MariaDB: "mariadb"}
	require.Equal(t, []string{"acme/solidping:next", "kuma", "mariadb"}, imagesOf(stacks, img))
	require.Equal(t, dbSQLite, stacks[0].db)
	require.IsType(t, uptimeKuma{}, stacks[1].tool)

	_, _, err = parsePlan("uptime-kuma-postgres", "1")
	require.ErrorIs(t, err, errUnknownStack)

	_, _, err = parsePlan("solidping-sqlite", "many")
	require.ErrorIs(t, err, errUsage)
}

func TestRotate(t *testing.T) {
	t.Parallel()

	stacks := []stack{{Name: "a"}, {Name: "b"}, {Name: "c"}}

	require.Equal(t, []stack{{Name: "b"}, {Name: "c"}, {Name: "a"}}, rotate(stacks, 4))
	require.Equal(t, "a", stacks[0].Name)
}

func TestToSampleReadsBothCgroupVersions(t *testing.T) {
	t.Parallel()

	stats := &container.StatsResponse{}
	stats.CPUStats.CPUUsage.TotalUsage = 7
	stats.MemoryStats.Usage = 100
	stats.MemoryStats.Stats = map[string]uint64{"anon": 40, "inactive_file": 30}

	got, err := toSample(stats)
	require.NoError(t, err)
	require.EqualValues(t, 40, got.AnonBytes)
	require.EqualValues(t, 70, got.WorkingSetBytes)
	require.Nil(t, got.DiskWriteBytes, "not reported is not zero")

	stats.MemoryStats.Stats = map[string]uint64{"total_rss": 50, "total_inactive_file": 20, "inactive_file": 1}
	stats.BlkioStats.IoServiceBytesRecursive = []container.BlkioStatEntry{
		{Op: "Read", Value: 5}, {Op: "Write", Value: 6}, {Op: "write", Value: 7},
	}

	got, err = toSample(stats)
	require.NoError(t, err)
	require.EqualValues(t, 50, got.AnonBytes)
	require.EqualValues(t, 80, got.WorkingSetBytes)
	require.EqualValues(t, 13, *got.DiskWriteBytes)

	_, err = toSample(&container.StatsResponse{})
	require.ErrorIs(t, err, errDocker)
}

func TestTargetCountsProbes(t *testing.T) {
	t.Parallel()

	target, err := startTarget(t.Context(), 0)
	require.NoError(t, err)
	t.Cleanup(target.close)

	server := httptest.NewServer(target.server.Handler)
	t.Cleanup(server.Close)

	for _, path := range []string{"/monitor/1", "/monitor/1", "/monitor/2", "/monitor/other"} {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, server.URL+path, http.NoBody)
		require.NoError(t, err)

		resp, err := server.Client().Do(req)
		require.NoError(t, err)
		require.NoError(t, resp.Body.Close())
	}

	require.Equal(t, 3, target.totalHits())
	require.Len(t, target.snapshot()[1], 2)
}

// TestKumaSeed plays the server side of the exchange recorded with Uptime Kuma
// 2.5.13.
func TestKumaSeed(t *testing.T) {
	t.Parallel()

	received := make(chan string, 10)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}

		defer func() { _ = conn.CloseNow() }()

		send := func(ctx context.Context, packets ...string) {
			for _, packet := range packets {
				_ = conn.Write(ctx, websocket.MessageText, []byte(packet))
			}
		}

		send(r.Context(), `0{"sid":"x"}`)

		// In order: connect, the answer to the ping, setup, login, add.
		for _, answers := range [][]string{
			{`40{"sid":"y"}`, `42["info",{}]`, `2`, `42["loginRequired"]`},
			nil,
			{`430[{"ok":true}]`},
			{`42["monitorList",{}]`, `431[{"ok":true}]`},
			{`432[{"ok":false,"msg":"nope"}]`},
		} {
			_, packet, err := conn.Read(r.Context())
			if err != nil {
				return
			}

			received <- string(packet)
			send(r.Context(), answers...)
		}

		// Until the client leaves.
		_, _, _ = conn.Read(r.Context())
	}))
	t.Cleanup(server.Close)

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	err := uptimeKuma{}.seed(ctx, server.URL, []string{"http://acme.com"}, time.Minute)
	require.ErrorIs(t, err, errSocketIO)
	require.ErrorContains(t, err, "nope")

	require.Equal(t, "40", <-received)
	require.Equal(t, "3", <-received)
	require.Equal(t, `420["setup","bench","bench-First-Pass-1"]`, <-received)
	require.Contains(t, <-received, `421["login",`)
	require.Contains(t, <-received, `"url":"http://acme.com"`)
}
