package main

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"text/tabwriter"
	"time"
)

func createRunDir(base string) (string, error) {
	if err := os.MkdirAll(base, 0o700); err != nil {
		return "", err
	}
	stamp := time.Now().UTC().Format("20060102T150405Z")
	for i := 0; i < 100; i++ {
		name := stamp
		if i > 0 {
			name = fmt.Sprintf("%s-%d", stamp, i)
		}
		p := filepath.Join(base, name)
		err := os.Mkdir(p, 0o700)
		if err == nil {
			return p, nil
		}
		if !os.IsExist(err) {
			return "", err
		}
	}
	return "", fmt.Errorf("could not create a unique run directory under %s", base)
}

var resultHeader = []string{
	"hostname", "serial", "bmc_host", "status", "state", "verified",
	"started_at", "completed_at", "duration_seconds", "error", "log_dir",
}

// ResultWriter appends results incrementally so a crash still leaves a usable file.
type ResultWriter struct {
	mu   sync.Mutex
	f    *os.File
	w    *csv.Writer
	path string
}

func NewResultWriter(path, runDir string) (*ResultWriter, error) {
	if strings.TrimSpace(path) == "" {
		path = filepath.Join(runDir, "results.csv")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return nil, fmt.Errorf("create results file: %w", err)
	}
	w := csv.NewWriter(f)
	if err := w.Write(resultHeader); err != nil {
		f.Close()
		return nil, err
	}
	w.Flush()
	return &ResultWriter{f: f, w: w, path: path}, nil
}

func (r *ResultWriter) Path() string { return r.path }

func (r *ResultWriter) Write(res *HostResult) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	row := []string{
		res.Hostname,
		res.Serial,
		res.BMC,
		res.Status,
		res.State,
		strconv.FormatBool(res.Verified),
		formatTime(res.Started),
		formatTime(res.Completed),
		fmt.Sprintf("%.1f", res.Duration().Seconds()),
		res.Error,
		res.LogDir,
	}
	if err := r.w.Write(row); err != nil {
		return err
	}
	r.w.Flush()
	return r.w.Error()
}

func (r *ResultWriter) Close() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.w.Flush()
	if err := r.w.Error(); err != nil {
		r.f.Close()
		return err
	}
	return r.f.Close()
}

func formatTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

type ResultRow struct {
	Hostname string
	Status   string
}

func ReadResults(path string) ([]ResultRow, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	r := csv.NewReader(f)
	r.FieldsPerRecord = -1
	records, err := r.ReadAll()
	if err != nil {
		return nil, err
	}
	if len(records) == 0 {
		return nil, nil
	}
	idx := map[string]int{}
	for i, h := range records[0] {
		idx[normHeader(h)] = i
	}
	hi, ok := idx["hostname"]
	if !ok {
		return nil, fmt.Errorf("%s has no hostname column", path)
	}
	si, ok := idx["status"]
	if !ok {
		return nil, fmt.Errorf("%s has no status column", path)
	}
	var out []ResultRow
	for _, row := range records[1:] {
		if hi >= len(row) || si >= len(row) {
			continue
		}
		out = append(out, ResultRow{Hostname: strings.TrimSpace(row[hi]), Status: strings.TrimSpace(row[si])})
	}
	return out, nil
}

func SelectRetryHosts(hosts []*Host, rows []ResultRow, statuses []string) ([]*Host, []string) {
	want := map[string]bool{}
	for _, s := range statuses {
		want[strings.ToLower(strings.TrimSpace(s))] = true
	}
	selected := map[string]bool{}
	for _, r := range rows {
		if want[strings.ToLower(r.Status)] {
			selected[r.Hostname] = true
		}
	}
	var out []*Host
	for _, h := range hosts {
		if selected[h.Hostname] {
			out = append(out, h)
		}
	}
	var missing []string
	known := map[string]bool{}
	for _, h := range hosts {
		known[h.Hostname] = true
	}
	for name := range selected {
		if !known[name] {
			missing = append(missing, name)
		}
	}
	sort.Strings(missing)
	return out, missing
}

func FindLatestResults(logDir string) (string, error) {
	entries, err := os.ReadDir(logDir)
	if err != nil {
		return "", err
	}
	var candidates []string
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		p := filepath.Join(logDir, e.Name(), "results.csv")
		if _, err := os.Stat(p); err == nil {
			candidates = append(candidates, p)
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(candidates)))
	if len(candidates) == 0 {
		return "", fmt.Errorf("no results.csv found under %s", logDir)
	}
	return candidates[0], nil
}

func FilterHosts(hosts []*Host, only []string) []*Host {
	if len(only) == 0 {
		return hosts
	}
	want := map[string]bool{}
	for _, s := range only {
		for _, part := range strings.Split(s, ",") {
			if p := strings.TrimSpace(part); p != "" {
				want[p] = true
			}
		}
	}
	var out []*Host
	for _, h := range hosts {
		if want[h.Hostname] {
			out = append(out, h)
		}
	}
	return out
}

func PrintSummary(w io.Writer, results []*HostResult) int {
	counts := map[string]int{}
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "HOST\tSTATUS\tSTATE\tVERIFIED\tDURATION\tERROR")
	for _, r := range results {
		counts[r.Status]++
		errText := r.Error
		if len(errText) > 80 {
			errText = errText[:77] + "..."
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%t\t%s\t%s\n",
			r.Hostname, r.Status, r.State, r.Verified, r.Duration().Round(time.Second), errText)
	}
	tw.Flush()

	fmt.Fprintf(w, "\n")
	fmt.Fprintf(w, "total=%d", len(results))
	for _, status := range []string{StatusSuccess, StatusSuccessUnverified, StatusPreflightOK, StatusFailed, StatusUnknown, StatusSkipped} {
		if counts[status] > 0 {
			fmt.Fprintf(w, " %s=%d", status, counts[status])
		}
	}
	fmt.Fprintln(w)

	if counts[StatusFailed] > 0 || counts[StatusUnknown] > 0 {
		return 1
	}
	return 0
}

func WriteSummaryJSON(runDir string, results []*HostResult) error {
	counts := map[string]int{}
	for _, r := range results {
		counts[r.Status]++
	}
	summary := struct {
		Completed string         `json:"completed_at"`
		Total     int            `json:"total"`
		Counts    map[string]int `json:"counts"`
		Results   []*HostResult  `json:"results"`
	}{
		Completed: time.Now().UTC().Format(time.RFC3339),
		Total:     len(results),
		Counts:    counts,
		Results:   results,
	}
	b, err := json.MarshalIndent(summary, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(runDir, "summary.json"), b, 0o600)
}
