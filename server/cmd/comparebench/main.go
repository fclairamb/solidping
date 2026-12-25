// Command comparebench measures SolidPing and Uptime Kuma side by side, under
// the same conditions: the official images, the same limits, the same target,
// each driven through its public interface with its own defaults.
//
// The protocol, its rules and its known limits are in
// wiki/competitors/benchmark-uptime-kuma/. Read them before publishing a number.
//
//	comparebench                                       # all four stacks
//	comparebench -monitors 0,100,500 -reps 5
//	comparebench -stacks solidping-sqlite,solidping-sqlite@solidping:candidate
//	comparebench -render idle.json,load.json -label all  # one set of tables from several benches
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

var errUsage = errors.New("usage")

// minInterval is the shortest one SolidPing accepts for an HTTP check.
const minInterval = 10 * time.Second

type options struct {
	settings settings
	images   images
	stacks   string
	monitors string
	outDir   string
	label    string
	render   string
}

func parseOptions(args []string) (*options, error) {
	opts := &options{}
	flags := flag.NewFlagSet("comparebench", flag.ContinueOnError)

	flags.StringVar(&opts.stacks, "stacks", strings.Join(stackNames(), ","),
		"stacks to compare; name@image compares two builds of a tool")
	flags.StringVar(&opts.monitors, "monitors", "0,500", "monitor counts; 0 measures the idle cost")
	flags.DurationVar(&opts.settings.Interval, "interval", time.Minute, "interval of every monitor")
	flags.DurationVar(&opts.settings.WarmUp, "warmup", 5*time.Minute, "wait between the seeding and the window")
	flags.DurationVar(&opts.settings.Window, "window", 10*time.Minute, "measured window")
	flags.DurationVar(&opts.settings.TargetLatency, "target-latency", 20*time.Millisecond,
		"time the monitored server takes to answer")
	flags.IntVar(&opts.settings.Repetitions, "reps", 5, "repetitions, each from an empty database")
	flags.StringVar(&opts.settings.Limits.CPUs, "cpus", "2", "CPU limit of each container")
	flags.StringVar(&opts.settings.Limits.Memory, "memory", "1g", "memory limit of each container, without swap")
	flags.StringVar(&opts.settings.Limits.Cpuset, "cpuset", "", "pin the containers to these CPUs, such as 0,1")
	flags.BoolVar(&opts.settings.Diagnose, "diagnose", false,
		"record the most expensive PostgreSQL queries; the numbers of such a bench are not comparable")
	flags.StringVar(&opts.images.SolidPing, "solidping-image", "ghcr.io/solidping/solidping:latest", "SolidPing image")
	flags.StringVar(&opts.images.UptimeKuma, "kuma-image", "louislam/uptime-kuma:2", "Uptime Kuma image")
	flags.StringVar(&opts.images.Postgres, "postgres-image", "postgres:19", "PostgreSQL image")
	flags.StringVar(&opts.images.MariaDB, "mariadb-image", "mariadb:13", "MariaDB image")
	flags.StringVar(&opts.outDir, "out-dir", "bench-results", "where the reports go")
	flags.StringVar(&opts.label, "label", "compare", "name of the reports")
	flags.StringVar(&opts.render, "render", "",
		"merge existing JSON reports, comma separated, into one, without measuring")

	if err := flags.Parse(args); err != nil {
		return nil, fmt.Errorf("%w: %w", errUsage, err)
	}

	cfg := &opts.settings
	if cfg.Interval < minInterval || cfg.Repetitions < 1 {
		return nil, fmt.Errorf("%w: -interval is at least %s, -reps at least 1", errUsage, minInterval)
	}

	// Otherwise the number of probes in the window depends on when each tool
	// happens to send them.
	if cfg.Window < cfg.Interval || cfg.Window%cfg.Interval != 0 {
		return nil, fmt.Errorf("%w: -window is a whole number of intervals", errUsage)
	}

	return opts, nil
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)

	err := run(ctx, os.Args[1:])

	stop()

	if err != nil && !errors.Is(err, flag.ErrHelp) {
		slog.Error("comparebench failed", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	opts, err := parseOptions(args)
	if err != nil {
		return err
	}

	if err = os.MkdirAll(opts.outDir, 0o750); err != nil {
		return fmt.Errorf("output directory: %w", err)
	}

	if opts.render != "" {
		return mergeReports(strings.Split(opts.render, ","), filepath.Join(opts.outDir, opts.label))
	}

	stacks, counts, err := parsePlan(opts.stacks, opts.monitors)
	if err != nil {
		return err
	}

	runner, err := newRunner(ctx, &opts.settings, &opts.images, opts.outDir)
	if err != nil {
		return err
	}

	host, err := describeHost(ctx, imagesOf(stacks, &opts.images))
	if err != nil {
		return err
	}

	rep := &report{StartedAt: time.Now(), Host: host, Settings: opts.settings}
	path := filepath.Join(opts.outDir, opts.label)

	for repetition := range opts.settings.Repetitions {
		for _, monitors := range counts {
			order := rotate(stacks, repetition)
			for index := range order {
				stk := &order[index]

				result, err := runner.run(ctx, stk, monitors, repetition+1)
				if err != nil {
					return fmt.Errorf("%s, %d monitors, repetition %d: %w", stk.Name, monitors, repetition+1, err)
				}

				rep.Runs = append(rep.Runs, *result)

				slog.InfoContext(ctx, "measured", "stack", stk.Name, "monitors", monitors, "repetition", repetition+1,
					"cores", result.cores(), "anonMiB", result.anonMiB(), "probes", result.Schedule.Probes)

				// After every run: an interrupted bench keeps what it measured.
				if err := rep.save(path); err != nil {
					return err
				}
			}
		}
	}

	return nil
}

func parsePlan(stackList, monitorList string) ([]stack, []int, error) {
	var (
		stacks []stack
		counts []int
	)

	for value := range strings.SplitSeq(stackList, ",") {
		stk, err := parseStack(strings.TrimSpace(value))
		if err != nil {
			return nil, nil, err
		}

		stacks = append(stacks, stk)
	}

	for value := range strings.SplitSeq(monitorList, ",") {
		count, err := strconv.Atoi(strings.TrimSpace(value))
		if err != nil || count < 0 {
			return nil, nil, fmt.Errorf("%w: -monitors %q", errUsage, value)
		}

		counts = append(counts, count)
	}

	return stacks, counts, nil
}

func imagesOf(stacks []stack, img *images) []string {
	var out []string

	for index := range stacks {
		out = append(out, stacks[index].appImage(img))

		if image := stacks[index].dbImage(img); image != "" {
			out = append(out, image)
		}
	}

	return out
}

// mergeReports writes the tables of several benches as one. The conditions
// shown are those of the first report.
func mergeReports(paths []string, out string) error {
	var merged *report

	for _, path := range paths {
		raw, err := os.ReadFile(path)
		if err != nil {
			return fmt.Errorf("read the report: %w", err)
		}

		var rep report
		if err := json.Unmarshal(raw, &rep); err != nil {
			return fmt.Errorf("decode %s: %w", path, err)
		}

		if merged == nil {
			merged = &rep

			continue
		}

		if rep.Settings.Limits != merged.Settings.Limits || !maps.Equal(rep.Host.Images, merged.Host.Images) {
			return fmt.Errorf("%w: %s was measured with other images or limits than %s", errUsage, path, paths[0])
		}

		merged.Runs = append(merged.Runs, rep.Runs...)
	}

	return merged.save(out)
}
