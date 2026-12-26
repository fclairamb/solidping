package main

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
	"time"
)

// report is a whole bench: every run as measured, and the conditions needed to
// repeat it. The tables are derived from it and can be rebuilt with -render.
type report struct {
	StartedAt time.Time   `json:"startedAt"`
	Host      hostInfo    `json:"host"`
	Settings  settings    `json:"settings"`
	Runs      []runResult `json:"runs"`
}

const reportMode = 0o644

func (r *report) save(path string) error {
	raw, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return fmt.Errorf("encode the report: %w", err)
	}

	if err := os.WriteFile(path+".json", append(raw, '\n'), reportMode); err != nil {
		return fmt.Errorf("write the report: %w", err)
	}

	if err := os.WriteFile(path+".md", []byte(r.markdown()), reportMode); err != nil {
		return fmt.Errorf("write the tables: %w", err)
	}

	return nil
}

// spread is one measure over the repetitions.
type spread struct{ Min, Median, Max float64 }

func spreadOf(values []float64) spread {
	return spread{Min: slices.Min(values), Median: median(values), Max: slices.Max(values)}
}

// overlaps is true when the ranges touch: repeating the bench could then have
// ranked the two stacks the other way round.
func (s spread) overlaps(other spread) bool { return s.Min <= other.Max && other.Min <= s.Max }

func (s spread) format(decimals int) string {
	if s.Min == s.Max {
		return fmt.Sprintf("%.*f", decimals, s.Median)
	}

	return fmt.Sprintf("%.*f (%.*f to %.*f)", decimals, s.Median, decimals, s.Min, decimals, s.Max)
}

func (r *report) of(stackName string, monitors int, measure func(*runResult) float64) []float64 {
	var out []float64

	for index := range r.Runs {
		if run := &r.Runs[index]; run.Stack == stackName && run.Monitors == monitors {
			out = append(out, measure(run))
		}
	}

	return out
}

// stacks and counts keep the order of the first repetition.
func (r *report) stacks() []string {
	var out []string

	for index := range r.Runs {
		if !slices.Contains(out, r.Runs[index].Stack) {
			out = append(out, r.Runs[index].Stack)
		}
	}

	return out
}

func (r *report) counts() []int {
	var out []int

	for index := range r.Runs {
		if !slices.Contains(out, r.Runs[index].Monitors) {
			out = append(out, r.Runs[index].Monitors)
		}
	}

	slices.Sort(out)

	return out
}

func (r *report) markdown() string {
	var out strings.Builder

	fmt.Fprintf(&out, "Started %s. Interval %s, warm-up %s, window %s, %d repetition(s) planned, target latency %s. "+
		"Each container: %s CPU, %s of memory, no swap%s.\n\n",
		r.StartedAt.UTC().Format("2006-01-02 15:04 UTC"), r.Settings.Interval, r.Settings.WarmUp, r.Settings.Window,
		r.Settings.Repetitions, r.Settings.TargetLatency, r.Settings.Limits.CPUs, r.Settings.Limits.Memory,
		cpusetNote(r.Settings.Limits.Cpuset))
	fmt.Fprintf(&out, "Host: %s, %s CPUs (%s), Linux %s, Docker %s, cgroup v%s.\n\n",
		r.Host.Arch, r.Host.CPUs, r.Host.CPUModel, r.Host.Kernel, r.Host.Docker, r.Host.CgroupVersion)

	if r.Settings.Diagnose {
		out.WriteString("**Diagnostic run: the database carries extra instrumentation. Not comparable.**\n\n")
	}

	out.WriteString("Cells are the median, then the lowest and highest repetition.\n\n")

	for _, monitors := range r.counts() {
		r.writeCount(&out, monitors)
	}

	r.writeMarginal(&out)

	return out.String()
}

func cpusetNote(cpuset string) string {
	if cpuset == "" {
		return ""
	}

	return ", pinned to CPUs " + cpuset
}

type column struct {
	title    string
	decimals int
	measure  func(*runResult) float64
}

const millisPerSecond = 1000

func costColumns() []column {
	return []column{
		{"CPU (millicores)", 1, func(run *runResult) float64 { return run.cores() * millisPerSecond }},
		{"of which database", 1, func(run *runResult) float64 {
			if run.DB == nil {
				return 0
			}

			return run.DB.Cores * millisPerSecond
		}},
		{"Memory, anonymous (MiB)", 1, (*runResult).anonMiB},
		{"Database after the run (MiB)", 1, func(run *runResult) float64 { return run.DatabaseMiB }},
		{"Boot (s)", 1, func(run *runResult) float64 { return run.ReadySeconds }},
	}
}

func workColumns() []column {
	return []column{
		{"Probes received / expected (%)", 1, func(run *runResult) float64 { return run.Schedule.completeness() * 100 }},
		{"Results stored / probes (%)", 1, func(run *runResult) float64 {
			return float64(run.ResultsStored) / float64(run.ProbesServed) * 100
		}},
		{"Interval error p50 (ms)", 0, func(run *runResult) float64 { return run.Schedule.GapErrorP50Ms }},
		{"p99 (ms)", 0, func(run *runResult) float64 { return run.Schedule.GapErrorP99Ms }},
		{"Late by half an interval", 0, func(run *runResult) float64 { return float64(run.Schedule.MissedTicks) }},
		{"Busiest second (probes)", 0, func(run *runResult) float64 { return float64(run.Schedule.BusiestSecond) }},
		{"Connections per probe", 2, func(run *runResult) float64 {
			return float64(run.NewConnections) / float64(run.Schedule.Probes)
		}},
		{"Creating the monitors (s)", 1, func(run *runResult) float64 { return run.SeedSeconds }},
	}
}

func (r *report) writeCount(out *strings.Builder, monitors int) {
	if monitors == 0 {
		out.WriteString("### Idle, no monitor\n\n")
	} else {
		fmt.Fprintf(out, "### %d monitors\n\n", monitors)
	}

	r.writeTable(out, monitors, costColumns())
	r.writePeakLoad(out, monitors)

	if monitors == 0 {
		return
	}

	r.writeTable(out, monitors, workColumns())
	r.writeVerdicts(out, monitors)
}

// writePeakLoad says how quiet the machine was, all stacks together. Older
// reports do not have it.
func (r *report) writePeakLoad(out *strings.Builder, monitors int) {
	peaks := make([]float64, 0, len(r.Runs))

	for _, name := range r.stacks() {
		peaks = append(peaks, r.of(name, monitors, func(run *runResult) float64 { return run.PeakLoad })...)
	}

	if len(peaks) == 0 || slices.Max(peaks) == 0 {
		return
	}

	fmt.Fprintf(out, "Highest 1-minute load of the machine during a window: %s.\n\n", spreadOf(peaks).format(2))
}

func (r *report) writeTable(out *strings.Builder, monitors int, columns []column) {
	out.WriteString("| Stack |")

	for index := range columns {
		out.WriteString(" " + columns[index].title + " |")
	}

	out.WriteString("\n|---|" + strings.Repeat("---:|", len(columns)) + "\n")

	for _, name := range r.stacks() {
		out.WriteString("| " + name + " |")

		for index := range columns {
			values := r.of(name, monitors, columns[index].measure)
			if len(values) == 0 {
				out.WriteString(" not measured |")

				continue
			}

			out.WriteString(" " + spreadOf(values).format(columns[index].decimals) + " |")
		}

		out.WriteString("\n")
	}

	out.WriteString("\n")
}

// minRepetitions is what it takes to know a spread at all.
const minRepetitions = 3

// minDifference is the smallest gap between two medians worth a verdict. Three
// close repetitions can be apart by chance, all the more with many pairs.
const minDifference = 0.05

// writeVerdicts compares the stacks two by two, SQLite with SQLite and database
// server with database server, and refuses to rank those whose ranges overlap.
func (r *report) writeVerdicts(out *strings.Builder, monitors int) {
	names := r.stacks()
	onSQLite := func(name string) bool { return strings.Contains(name, "-"+string(dbSQLite)) }

	measures := []column{
		{"CPU", 1, (*runResult).cores},
		{"memory", 1, (*runResult).anonMiB},
	}

	for index := range measures {
		for first := range names {
			for second := first + 1; second < len(names); second++ {
				left := r.of(names[first], monitors, measures[index].measure)
				right := r.of(names[second], monitors, measures[index].measure)

				if len(left) == 0 || len(right) == 0 || onSQLite(names[first]) != onSQLite(names[second]) {
					continue
				}

				fmt.Fprintf(out, "- %s, %s and %s: %s\n",
					measures[index].title, names[first], names[second], verdict(names[first], names[second], left, right))
			}
		}
	}

	out.WriteString("\n")
}

func verdict(leftName, rightName string, left, right []float64) string {
	if min(len(left), len(right)) < minRepetitions {
		return fmt.Sprintf("no verdict, it takes %d repetitions.", minRepetitions)
	}

	leftSpread, rightSpread := spreadOf(left), spreadOf(right)
	if leftSpread.overlaps(rightSpread) {
		return "no difference shown, the ranges overlap."
	}

	lower, higher, name := leftSpread.Median, rightSpread.Median, leftName
	if higher < lower {
		lower, higher, name = higher, lower, rightName
	}

	saving := 1 - lower/higher
	if saving < minDifference {
		return fmt.Sprintf("no difference shown, it is under %.0f%%.", minDifference*100)
	}

	return fmt.Sprintf("%s uses %.0f%% less.", name, saving*100)
}

// writeMarginal separates what a tool costs for existing from what each probe
// adds: the two do not scale the same way.
func (r *report) writeMarginal(out *strings.Builder) {
	counts := r.counts()
	if len(counts) == 0 || counts[0] != 0 {
		return
	}

	out.WriteString("### Cost of one probe\n\n" +
		"CPU above the idle median, divided by the probes received during the window.\n\n")

	columns := counts[1:]

	out.WriteString("| Stack |")

	for _, monitors := range columns {
		fmt.Fprintf(out, " %d monitors (ms of CPU) |", monitors)
	}

	out.WriteString("\n|---|" + strings.Repeat("---:|", len(columns)) + "\n")

	for _, name := range r.stacks() {
		idle := median(r.of(name, 0, (*runResult).cores))

		out.WriteString("| " + name + " |")

		for _, monitors := range columns {
			perProbe := r.of(name, monitors, func(run *runResult) float64 {
				return (run.cores() - idle) * run.WindowSeconds / float64(run.Schedule.Probes) * millisPerSecond
			})

			if len(perProbe) == 0 || math.IsNaN(idle) {
				out.WriteString(" not measured |")

				continue
			}

			out.WriteString(" " + spreadOf(perProbe).format(2) + " |")
		}

		out.WriteString("\n")
	}
}
