package main

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/fclairamb/solidping/server/internal/db/sqlitedriver"
)

// settings are the conditions every run of a bench shares.
type settings struct {
	Interval      time.Duration `json:"interval"`
	WarmUp        time.Duration `json:"warmUp"`
	Window        time.Duration `json:"window"`
	TargetLatency time.Duration `json:"targetLatency"`
	Repetitions   int           `json:"repetitions"`
	Limits        limits        `json:"limitsPerContainer"`
	Diagnose      bool          `json:"diagnose,omitempty"`
}

// usage is what one container used during the window.
type usage struct {
	// Cores is the average number of CPU cores in use.
	Cores float64 `json:"cores"`
	// AnonMiB and WorkingSetMiB are medians over the window.
	AnonMiB          float64 `json:"anonMiB"`
	WorkingSetMiB    float64 `json:"workingSetMiB"`
	ThrottledPeriods uint64  `json:"throttledPeriods"`
	// DiskWriteMiB is nil when the host does not report block I/O.
	DiskWriteMiB *float64 `json:"diskWriteMiB,omitempty"`
}

// runResult is one stack, started from nothing, measured once.
type runResult struct {
	Stack      string    `json:"stack"`
	Image      string    `json:"image"`
	DBImage    string    `json:"dbImage,omitempty"`
	Monitors   int       `json:"monitors"`
	Repetition int       `json:"repetition"`
	StartedAt  time.Time `json:"startedAt"`
	// LoadAverage of the host just before the run, empty when unknown.
	LoadAverage string `json:"loadAverage,omitempty"`
	// PeakLoad is the highest 1-minute load average of the host during the
	// window, 0 when unknown: what else ran on the machine shows here.
	PeakLoad      float64 `json:"peakLoad,omitempty"`
	WindowSeconds float64 `json:"windowSeconds"`

	ReadySeconds float64 `json:"readySeconds"`
	SeedSeconds  float64 `json:"seedSeconds"`

	App usage  `json:"app"`
	DB  *usage `json:"db,omitempty"`

	Schedule scheduleStats `json:"schedule"`
	// NewConnections is how many TCP connections the target saw opened during
	// the window: about one per probe without connection reuse.
	NewConnections int64 `json:"newConnections"`

	// Over the whole run, warm-up included: the probes the target answered, and
	// the successful results found in the tool's own database once stopped.
	ProbesServed  int `json:"probesServed"`
	ResultsStored int `json:"resultsStored"`
	// DatabaseMiB is the size of the database after the run.
	DatabaseMiB float64 `json:"databaseMiB"`

	TopQueries []string `json:"topQueries,omitempty"`
}

// cores is the CPU of the whole stack.
func (r *runResult) cores() float64 {
	if r.DB == nil {
		return r.App.Cores
	}

	return r.App.Cores + r.DB.Cores
}

func (r *runResult) anonMiB() float64 {
	if r.DB == nil {
		return r.App.AnonMiB
	}

	return r.App.AnonMiB + r.DB.AnonMiB
}

const (
	bytesPerMiB = 1 << 20
	sampleEvery = 5 * time.Second
	bootTimeout = 3 * time.Minute
)

// runner measures one stack at a time: two at once would share the CPU.
type runner struct {
	settings settings
	images   images
	sampler  *sampler
	// scratch receives the SQLite files copied out of the containers.
	scratch string
}

func newRunner(ctx context.Context, cfg *settings, img *images, scratch string) (*runner, error) {
	api, err := newEngineClient(ctx)
	if err != nil {
		return nil, err
	}

	return &runner{settings: *cfg, images: *img, sampler: &sampler{api: api}, scratch: scratch}, nil
}

//nolint:contextcheck // removeStack has its own deadline: an interrupted run cleans up too
func (r *runner) run(ctx context.Context, stk *stack, monitors, repetition int) (*runResult, error) {
	const (
		network = "comparebench"
		appName = "comparebench-app"
		dbHost  = "comparebench-db"
	)

	// What an interrupted bench may have left, then what this run leaves.
	removeStack(network, []string{appName, dbHost})
	defer removeStack(network, []string{appName, dbHost})

	target, err := startTarget(ctx, r.settings.TargetLatency)
	if err != nil {
		return nil, err
	}
	defer target.close()

	result := &runResult{
		Stack: stk.Name, Image: stk.appImage(&r.images), DBImage: stk.dbImage(&r.images),
		Monitors: monitors, Repetition: repetition, StartedAt: time.Now(),
		LoadAverage: loadAverage(ctx),
	}

	if _, err := docker(ctx, "network", "create", network); err != nil {
		return nil, err
	}

	containers := []string{appName}

	if spec := stk.dbContainer(dbHost, result.DBImage, r.settings.Diagnose); spec != nil {
		if err := r.startDatabase(ctx, stk, network, spec); err != nil {
			return nil, err
		}

		containers = append(containers, dbHost)
	}

	spec := stk.tool.app(appName, result.Image, stk.db, dbHost)
	if err := r.startApp(ctx, stk, network, spec, target, result); err != nil {
		return nil, err
	}

	if err := r.sampler.checkEngine(ctx, containers, r.settings.Limits); err != nil {
		return nil, err
	}

	slog.InfoContext(ctx, "warming up", "stack", stk.Name, "monitors", monitors, "for", r.settings.WarmUp)

	if err := sleep(ctx, r.settings.WarmUp); err != nil {
		return nil, err
	}

	if r.settings.Diagnose && stk.db == dbPostgres {
		if _, err := stk.dbQuery(ctx, dbHost, "SELECT pg_stat_statements_reset()"); err != nil {
			return nil, err
		}
	}

	if err := r.measure(ctx, containers, target, result); err != nil {
		return nil, err
	}

	if r.settings.Diagnose && stk.db == dbPostgres {
		top, err := stk.dbQuery(ctx, dbHost, topQueries)
		if err != nil {
			return nil, err
		}

		result.TopQueries = strings.Split(top, "\n")
	}

	return result, r.audit(ctx, stk, appName, dbHost, target, result)
}

// topQueries is the diagnostic view of what PostgreSQL spends its time on.
const topQueries = `SELECT calls, round(total_exec_time::numeric, 1) AS ms, wal_bytes,
	left(regexp_replace(query, '\s+', ' ', 'g'), 400)
	FROM pg_stat_statements ORDER BY total_exec_time DESC LIMIT 25`

func (r *runner) startDatabase(ctx context.Context, stk *stack, network string, spec *containerSpec) error {
	if err := runContainer(ctx, network, spec, r.settings.Limits); err != nil {
		return err
	}

	if err := waitUntil(ctx, string(stk.db), bootTimeout, func() bool { return stk.dbReady(ctx, spec.name) }); err != nil {
		return err
	}

	if !r.settings.Diagnose || stk.db != dbPostgres {
		return nil
	}

	_, err := stk.dbQuery(ctx, spec.name, "CREATE EXTENSION pg_stat_statements")

	return err
}

func (r *runner) startApp(
	ctx context.Context, stk *stack, network string, spec *containerSpec, target *monitoredTarget, result *runResult,
) error {
	begin := time.Now()

	if err := runContainer(ctx, network, spec, r.settings.Limits); err != nil {
		return err
	}

	baseURL, err := publishedURL(ctx, spec.name, spec.publish)
	if err != nil {
		return err
	}

	if err := waitUntil(ctx, stk.Name, bootTimeout, func() bool { return stk.tool.ready(ctx, baseURL) }); err != nil {
		return err
	}

	result.ReadySeconds = time.Since(begin).Seconds()

	urls := make([]string, result.Monitors)
	for index := range urls {
		urls[index] = target.url(index)
	}

	begin = time.Now()

	if err := stk.tool.seed(ctx, baseURL, urls, r.settings.Interval); err != nil {
		return err
	}

	result.SeedSeconds = time.Since(begin).Seconds()

	return nil
}

// measure samples the containers over the window. The CPU is the difference of
// the kernel's own counters between the first and the last sample; the samples
// in between only serve the memory.
func (r *runner) measure(ctx context.Context, containers []string, target *monitoredTarget, result *runResult) error {
	samples := make([][]sample, len(containers))
	from, connsBefore := time.Now(), target.connections()
	deadline := from.Add(r.settings.Window)

	for {
		for index, name := range containers {
			reading, err := r.sampler.read(ctx, name)
			if err != nil {
				return err
			}

			samples[index] = append(samples[index], reading)
		}

		result.PeakLoad = max(result.PeakLoad, oneMinuteLoad(loadAverage(ctx)))

		left := time.Until(deadline)
		if left <= 0 {
			break
		}

		if err := sleep(ctx, min(sampleEvery, left)); err != nil {
			return err
		}
	}

	to := time.Now()

	result.WindowSeconds = to.Sub(from).Seconds()
	result.NewConnections = target.connections() - connsBefore
	result.Schedule = analyzeSchedule(target.snapshot(), result.Monitors, r.settings.Interval, from, to)
	result.App = summarize(samples[0])

	if len(samples) > 1 {
		db := summarize(samples[1])
		result.DB = &db
	}

	return nil
}

func summarize(samples []sample) usage {
	first, last := &samples[0], &samples[len(samples)-1]

	anon := make([]float64, len(samples))
	workingSet := make([]float64, len(samples))

	for index := range samples {
		anon[index] = float64(samples[index].AnonBytes) / bytesPerMiB
		workingSet[index] = float64(samples[index].WorkingSetBytes) / bytesPerMiB
	}

	out := usage{
		Cores:            float64(last.CPUNanos-first.CPUNanos) / float64(last.At.Sub(first.At)),
		AnonMiB:          median(anon),
		WorkingSetMiB:    median(workingSet),
		ThrottledPeriods: last.ThrottledPeriods - first.ThrottledPeriods,
	}

	if first.DiskWriteBytes != nil && last.DiskWriteBytes != nil {
		written := float64(*last.DiskWriteBytes-*first.DiskWriteBytes) / bytesPerMiB
		out.DiskWriteMiB = &written
	}

	return out
}

// audit stops the tool, then compares what it stored with what the target
// served: a tool that skips or loses results would otherwise look cheap.
func (r *runner) audit(
	ctx context.Context, stk *stack, appName, dbHost string, target *monitoredTarget, result *runResult,
) error {
	// Stopped first, gracefully: the results still in memory get written.
	if _, err := docker(ctx, "stop", "-t", "30", appName); err != nil {
		return err
	}

	result.ProbesServed = target.totalHits()

	if stk.db == dbSQLite {
		return r.auditSQLite(ctx, stk, appName, result)
	}

	stored, err := queryNumber(ctx, stk, dbHost, stk.tool.storedQuery())
	if err != nil {
		return err
	}

	size, err := queryNumber(ctx, stk, dbHost, stk.sizeQuery())
	if err != nil {
		return err
	}

	result.ResultsStored, result.DatabaseMiB = stored, float64(size)/bytesPerMiB

	return nil
}

func queryNumber(ctx context.Context, stk *stack, dbHost, statement string) (int, error) {
	out, err := stk.dbQuery(ctx, dbHost, statement)
	if err != nil {
		return 0, err
	}

	number, err := strconv.Atoi(out)
	if err != nil {
		return 0, fmt.Errorf("answer to %q: %w", statement, err)
	}

	return number, nil
}

func (r *runner) auditSQLite(ctx context.Context, stk *stack, appName string, result *runResult) error {
	dir, err := os.MkdirTemp(r.scratch, "sqlite-")
	if err != nil {
		return fmt.Errorf("scratch: %w", err)
	}

	defer func() { _ = os.RemoveAll(dir) }()

	path := stk.tool.sqlitePath()

	// The whole directory: the last results can still be in the -wal file.
	if _, err = docker(ctx, "cp", appName+":"+filepath.Dir(path)+"/.", dir); err != nil {
		return err
	}

	local := filepath.Join(dir, filepath.Base(path))

	files, err := filepath.Glob(local + "*")
	if err != nil {
		return fmt.Errorf("list %s: %w", local, err)
	}

	for _, file := range files {
		info, statErr := os.Stat(file)
		if statErr != nil {
			return fmt.Errorf("size of %s: %w", file, statErr)
		}

		result.DatabaseMiB += float64(info.Size()) / bytesPerMiB
	}

	db, err := sql.Open(sqlitedriver.Name, "file:"+local)
	if err != nil {
		return fmt.Errorf("open %s: %w", local, err)
	}

	defer func() { _ = db.Close() }()

	if err := db.QueryRowContext(ctx, stk.tool.storedQuery()).Scan(&result.ResultsStored); err != nil {
		return fmt.Errorf("count the results in %s: %w", local, err)
	}

	return nil
}

func sleep(ctx context.Context, delay time.Duration) error {
	select {
	case <-ctx.Done():
		return fmt.Errorf("interrupted: %w", ctx.Err())
	case <-time.After(delay):
		return nil
	}
}

// rotate returns the stacks starting at the offset-th: each repetition starts
// with another stack, so that none always runs on the coldest or the warmest
// machine.
func rotate(stacks []stack, offset int) []stack {
	offset %= len(stacks)

	return slices.Concat(stacks[offset:], stacks[:offset])
}
