//go:build ignore

// Command wave_golden_manifest generates and verifies work/wave/testdata/MANIFEST.json
// for the offline Elliott Wave golden fixtures.
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
)

const (
	waveDeskReferenceCommit = "824e95695460d845076d3a03347478ac62a3ce8e"
	waveAlgorithmVersion    = "wave-v5-unified-causal"
	waveCalendarVersion     = "openbar-calendar-v4-authoritative"
)

type goldenManifest struct {
	SchemaVersion           int                   `json:"schema_version"`
	WaveDeskReferenceCommit string                `json:"wavedesk_reference_commit"`
	AlgorithmVersion        string                `json:"algorithm_version"`
	CalendarVersion         string                `json:"calendar_version"`
	GoVersion               string                `json:"go_version"`
	Fixtures                []goldenManifestEntry `json:"fixtures"`
}

type goldenManifestEntry struct {
	File         string `json:"file"`
	Name         string `json:"name"`
	SHA256       string `json:"sha256"`
	SizeBytes    int64  `json:"size_bytes"`
	Symbol       string `json:"symbol"`
	Calendar     string `json:"calendar"`
	Preset       string `json:"preset"`
	DailyCount   int    `json:"daily_count"`
	HourlyCount  int    `json:"hourly_count"`
	EarliestDate string `json:"earliest_date"`
	LatestDate   string `json:"latest_date"`
	AsOf         string `json:"as_of"`
	HighestLevel string `json:"highest_level"`
	ParityScope  string `json:"parity_scope"`
}

type rawFixtureSummary struct {
	Name  string `json:"name"`
	Input struct {
		Symbol   string            `json:"symbol"`
		Calendar string            `json:"calendar"`
		AsOf     string            `json:"as_of"`
		Preset   string            `json:"preset"`
		Daily    []json.RawMessage `json:"daily"`
		Hourly   []json.RawMessage `json:"hourly"`
	} `json:"input"`
	Expected struct {
		EarliestDate string `json:"earliest_date"`
		LatestDate   string `json:"latest_date"`
		HighestLevel string `json:"highest_level"`
	} `json:"expected"`
}

func scanGoldenFixtures(dir string) ([]goldenManifestEntry, error) {
	files, err := filepath.Glob(filepath.Join(dir, "golden_*.json"))
	if err != nil {
		return nil, err
	}
	slices.Sort(files)
	if len(files) == 0 {
		return nil, fmt.Errorf("no golden_*.json files found in %s", dir)
	}
	entries := make([]goldenManifestEntry, 0, len(files))
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", f, err)
		}
		var fx rawFixtureSummary
		if err := json.Unmarshal(raw, &fx); err != nil {
			return nil, fmt.Errorf("decode %s: %w", f, err)
		}
		sum := sha256.Sum256(raw)
		entries = append(entries, goldenManifestEntry{
			File:         filepath.Base(f),
			Name:         fx.Name,
			SHA256:       hex.EncodeToString(sum[:]),
			SizeBytes:    int64(len(raw)),
			Symbol:       fx.Input.Symbol,
			Calendar:     fx.Input.Calendar,
			Preset:       fx.Input.Preset,
			DailyCount:   len(fx.Input.Daily),
			HourlyCount:  len(fx.Input.Hourly),
			EarliestDate: fx.Expected.EarliestDate,
			LatestDate:   fx.Expected.LatestDate,
			AsOf:         fx.Input.AsOf,
			HighestLevel: fx.Expected.HighestLevel,
			ParityScope:  "wavedesk-linear",
		})
	}
	return entries, nil
}

func main() {
	dir := flag.String("dir", "work/wave/testdata", "directory containing golden_*.json fixtures")
	out := flag.String("out", "work/wave/testdata/MANIFEST.json", "manifest output/verification path")
	verify := flag.Bool("verify", false, "verify MANIFEST.json against fixtures instead of writing")
	flag.Parse()

	entries, err := scanGoldenFixtures(*dir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "wave_golden_manifest: %v\n", err)
		os.Exit(1)
	}

	if *verify {
		raw, err := os.ReadFile(*out)
		if err != nil {
			fmt.Fprintf(os.Stderr, "wave_golden_manifest: read manifest %s: %v\n", *out, err)
			os.Exit(1)
		}
		var mf goldenManifest
		if err := json.Unmarshal(raw, &mf); err != nil {
			fmt.Fprintf(os.Stderr, "wave_golden_manifest: decode manifest: %v\n", err)
			os.Exit(1)
		}
		if mf.SchemaVersion != 1 ||
			mf.WaveDeskReferenceCommit != waveDeskReferenceCommit ||
			mf.AlgorithmVersion != waveAlgorithmVersion ||
			mf.CalendarVersion != waveCalendarVersion {
			fmt.Fprintf(os.Stderr, "wave_golden_manifest: header metadata mismatch in %s\n", *out)
			os.Exit(1)
		}
		if !slices.Equal(mf.Fixtures, entries) {
			fmt.Fprintf(os.Stderr, "wave_golden_manifest: fixture mismatch against %s (got %d entries, want %d)\n",
				*out, len(mf.Fixtures), len(entries))
			os.Exit(1)
		}
		fmt.Printf("ok: verified %d golden fixtures in %s\n", len(entries), *out)
		return
	}

	mf := goldenManifest{
		SchemaVersion:           1,
		WaveDeskReferenceCommit: waveDeskReferenceCommit,
		AlgorithmVersion:        waveAlgorithmVersion,
		CalendarVersion:         waveCalendarVersion,
		GoVersion:               runtime.Version(),
		Fixtures:                entries,
	}
	encoded, err := json.MarshalIndent(mf, "", "  ")
	if err != nil {
		fmt.Fprintf(os.Stderr, "wave_golden_manifest: marshal: %v\n", err)
		os.Exit(1)
	}
	encoded = append(encoded, '\n')
	if err := os.WriteFile(*out, encoded, 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "wave_golden_manifest: write %s: %v\n", *out, err)
		os.Exit(1)
	}
	fmt.Printf("wrote %s (%d fixtures)\n", *out, len(entries))
}
