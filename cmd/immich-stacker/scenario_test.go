package main

import (
	"bytes"
	"encoding/json/v2"
	"flag"
	"fmt"
	"math/rand/v2"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mutovkin/immich-stacker/internal/immichtest"
)

// output runs the command and returns its output and exit code as one text.
func output(t *testing.T, args ...string) string {
	t.Helper()
	var stdout, stderr strings.Builder
	code := run(args, &stdout, &stderr)
	return fmt.Sprintf("%s--- errors\n%s--- exit code %d\n", &stdout, &stderr, code)
}

// scenario applies a plan, applies it again and undoes it. It returns everything that can
// be seen from outside: output, changing requests, the journal and the remaining stacks.
func scenario(t *testing.T, failOn int) string {
	t.Helper()
	server := immichtest.New(immichtest.Library())
	if failOn > 0 {
		server.FailChange(failOn)
	}
	web := httptest.NewServer(server)
	defer web.Close()
	journals := t.TempDir()
	access := []string{"--url", web.URL, "--key-file", keyFile(t, immichtest.Key)}
	options := append(slices.Clone(access), "--library-id", "photos", "--show", "1000")
	apply := append([]string{"run"}, append(slices.Clone(options), "--apply", "--fix-covers", "--journal-dir", journals)...)

	var b strings.Builder
	section := func(name, text string) { fmt.Fprintf(&b, "=== %s\n%s", name, text) }
	section("dry run", output(t, append([]string{"run"}, options...)...))
	if n := len(server.Changes()); n != 0 {
		t.Fatalf("a dry run sent %d changing requests", n)
	}
	section("apply", output(t, apply...))
	files, err := filepath.Glob(filepath.Join(journals, "*.jsonl"))
	if err != nil || len(files) != 1 {
		t.Fatalf("journals = %q, %v; want one", files, err)
	}
	section("journal", readJournal(t, files[0]))
	if failOn == 0 {
		section("second apply", output(t, apply...))
	}
	section("undo", output(t, append([]string{"undo", files[0]}, access...)...))
	section("requests", strings.Join(server.Changes(), "\n")+"\n")
	section("stacks", stackList(server))
	undone, err := filepath.Glob(filepath.Join(journals, "*-undo.jsonl"))
	if err != nil || len(undone) != 1 {
		t.Fatalf("journals of the undo = %q, %v; want one", undone, err)
	}
	section("journal of the undo", readJournal(t, undone[0]))
	return strings.NewReplacer(files[0], "JOURNAL", undone[0], "UNDO-JOURNAL").Replace(b.String())
}

func readJournal(t *testing.T, name string) string {
	t.Helper()
	text, err := os.ReadFile(name) //nolint:gosec // written by this test
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for line := range bytes.Lines(text) {
		var entry any
		if err := json.Unmarshal(line, &entry); err != nil {
			t.Fatal(err)
		}
		sorted, err := json.Marshal(entry, json.Deterministic(true))
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(&b, "%s\n", sorted)
	}
	return b.String()
}

// stackList leaves out the IDs, because an undo creates stacks with new ones.
func stackList(server *immichtest.Server) string {
	var lines []string
	for _, stack := range server.Stacks() {
		slices.Sort(stack.Assets)
		lines = append(lines, fmt.Sprintf("%s: %s\n", stack.Cover, strings.Join(stack.Assets, ", ")))
	}
	slices.Sort(lines)
	return strings.Join(lines, "")
}

func wantSame(t *testing.T, name, got, want string) {
	t.Helper()
	gotLines, wantLines := strings.Split(got, "\n"), strings.Split(want, "\n")
	for i := range min(len(gotLines), len(wantLines)) {
		if gotLines[i] != wantLines[i] {
			t.Fatalf("%s: line %d is\n%s\nwant\n%s", name, i+1, gotLines[i], wantLines[i])
		}
	}
	if len(gotLines) != len(wantLines) {
		t.Fatalf("%s: %d lines, want %d", name, len(gotLines), len(wantLines))
	}
}

// Requests of the regroup in the simulated library, counted from 1.
const (
	secondDelete  = 43
	regroupCreate = 44
)

func TestRegroupRequests(t *testing.T) {
	t.Parallel()
	_, requests, _ := strings.Cut(scenario(t, 0), "=== requests\n")
	lines := strings.Split(requests, "\n")
	if !strings.HasPrefix(lines[secondDelete-1], "DELETE ") || !strings.HasPrefix(lines[regroupCreate-1], "POST ") {
		t.Errorf("requests %d and %d are %q", secondDelete, regroupCreate, lines[secondDelete-1:regroupCreate])
	}
}

var update = flag.Bool("update", false, "write the results to testdata instead of checking them")

// wantStored compares a result with the one in testdata. After a deliberate change of
// behaviour, run "go test ./cmd/immich-stacker -update" and review the difference.
func wantStored(t *testing.T, name, got string) {
	t.Helper()
	file := filepath.Join("testdata", name+".txt")
	if *update {
		if err := os.WriteFile(file, []byte(got), 0o644); err != nil { //nolint:gosec // a public file
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(file) //nolint:gosec // named by this test
	if err != nil {
		t.Fatal(err)
	}
	wantSame(t, name, got, string(want))
}

func TestScenarios(t *testing.T) {
	t.Parallel()
	for name, failOn := range map[string]int{
		"complete": 0, "failed-delete": secondDelete, "failed-create": regroupCreate,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			wantStored(t, name, scenario(t, failOn))
		})
	}
}

// restackScenario applies a plan with one gap and replaces the stacks for a smaller one.
func restackScenario(t *testing.T) string {
	t.Helper()
	server := immichtest.New(immichtest.Library())
	web := httptest.NewServer(server)
	defer web.Close()
	journals := t.TempDir()
	access := []string{"--url", web.URL, "--key-file", keyFile(t, immichtest.Key)}
	options := append([]string{"run", "--library-id", "photos", "--show", "0", "--journal-dir", journals}, access...)
	narrow := append(slices.Clone(options), "--gap", "0s")
	journal := func(name string) string { // so that no two runs of one second have the same name
		t.Helper()
		for _, f := range globbed(t, filepath.Join(journals, "2*.jsonl")) {
			if err := os.Rename(f, filepath.Join(journals, name)); err != nil {
				t.Fatal(err)
			}
		}
		return filepath.Join(journals, name)
	}

	var b strings.Builder
	section := func(name, text string) { fmt.Fprintf(&b, "=== %s\n%s", name, text) }
	if text := output(t, append(slices.Clone(options), "--apply")...); !strings.HasSuffix(text, "exit code 0\n") {
		t.Fatal(text)
	}
	journal("1.jsonl")
	before := stackList(server)
	server.Changes()
	section("smaller gap", output(t, narrow...))
	section("dry run", output(t, append(slices.Clone(narrow), "--restack")...))
	if stackList(server) != before {
		t.Fatal("a dry run changed the stacks")
	}
	section("log of a dry run", untimed(output(t, append(slices.Clone(narrow), "--restack", "--show", "2", "--log-format", "json")...)))
	section("apply", output(t, append(slices.Clone(narrow), "--restack", "--apply")...))
	restack := journal("2.jsonl")
	section("journal", readJournal(t, restack))
	section("stacks", stackList(server))
	section("undo", output(t, append([]string{"undo", restack}, access...)...))
	journal("3.jsonl")
	if after := stackList(server); after != before {
		t.Errorf("stacks after the undo:\n%s\nwant:\n%s", after, before)
	}
	section("the restored stacks are still known", output(t, append(slices.Clone(narrow), "--restack")...))
	return regexp.MustCompile(`[^ ]*/2[-0-9a-z]*\.jsonl`).ReplaceAllString(b.String(), "JOURNAL")
}

// albumScenario fills an album, changes nothing in a second run and undoes the first one.
func albumScenario(t *testing.T) string {
	t.Helper()
	server := immichtest.New(immichtest.Library())
	web := httptest.NewServer(server)
	defer web.Close()
	t.Setenv("IMMICH_STACKER_ALBUMS_EDITED", "Edited photos")
	journals := t.TempDir()
	access := []string{"--url", web.URL, "--key-file", keyFile(t, immichtest.Key)}
	options := append([]string{"run", "--library-id", "photos", "--show", "0", "--journal-dir", journals}, access...)

	var b strings.Builder
	section := func(name, text string) { fmt.Fprintf(&b, "=== %s\n%s", name, text) }
	section("dry run", output(t, options...))
	if n := len(server.Changes()); n != 0 {
		t.Fatalf("a dry run sent %d changing requests", n)
	}
	section("apply", output(t, append(slices.Clone(options), "--apply")...))
	list := func() string {
		var lines strings.Builder
		for _, album := range server.Albums() {
			fmt.Fprintf(&lines, "%s: %q\n", album.Name, album.Assets)
		}
		return lines.String()
	}
	section("albums", list())
	journal := globbed(t, filepath.Join(journals, "*.jsonl"))[0]
	lines := strings.SplitAfter(readJournal(t, journal), "\n")
	section("end of the journal", strings.Join(lines[len(lines)-5:], ""))
	section("second apply", output(t, append(slices.Clone(options), "--apply")...))
	section("undo", output(t, append([]string{"undo", journal}, access...)...))
	section("albums after the undo", list())
	return regexp.MustCompile(`[^ ]*/2[-0-9a-z]*\.jsonl`).ReplaceAllString(b.String(), "JOURNAL")
}

func TestAlbumScenario(t *testing.T) {
	wantStored(t, "albums", albumScenario(t))
}

func globbed(t *testing.T, pattern string) []string {
	t.Helper()
	files, err := filepath.Glob(pattern)
	if err != nil {
		t.Fatal(err)
	}
	return files
}

// untimed removes what differs from run to run.
func untimed(log string) string {
	return regexp.MustCompile(`"time":"[^"]*",|,"duration_ms":\d+`).ReplaceAllString(log, "")
}

func TestRestackScenario(t *testing.T) {
	t.Parallel()
	wantStored(t, "restack", restackScenario(t))
}

func TestRandomLibraries(t *testing.T) {
	t.Parallel()
	for seed := range uint64(2) {
		name := fmt.Sprintf("random-%d", seed)
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			web := httptest.NewServer(immichtest.New(randomLibrary(seed)))
			defer web.Close()
			wantStored(t, name, output(
				t, "run", "--url", web.URL, "--key-file", keyFile(t, immichtest.Key), "--show", "100000",
			))
		})
	}
}

func pick[T any](random *rand.Rand, values ...T) T { return values[random.IntN(len(values))] }

// randomLibrary returns shots with random pauses, exposures, versions and stacks.
func randomLibrary(seed uint64) ([]map[string]any, []immichtest.Stack) {
	random := rand.New(rand.NewPCG(seed, 1)) //nolint:gosec // repeatable on purpose
	var assets []map[string]any
	var stacks []immichtest.Stack
	taken := time.Date(2021, 9, 6, 8, 0, 0, 0, time.UTC)
	counter := 1000
	for range 400 {
		taken = taken.Add(time.Duration(random.IntN(3000)) * time.Millisecond)
		counter += pick(random, 1, 1, 1, 1, 1, 1, 2)
		stem := taken.Format("20060102-150405") + "-" + pick(random, "P", "P", "P", "P", "P", "IMG_") + fmt.Sprint(counter)
		photo := immichtest.Photo{
			Folder:   pick(random, "2021/A", "2021/A", "2021/A", "2021/A", "2021/A/DxO", "2021/B"),
			Exposure: pick[any](random, "1/100", "1/50", "1/200", "1/25", "1/400", "1/80", "1/125", 0.5, "2", nil),
			Model:    pick(random, "DC-G9", "DC-G9", "DC-G9", "DC-G9", "DC-G9", "DC-G9", "EOS"),
		}
		if random.IntN(20) > 0 {
			photo.Taken = taken
		}
		var ids []string
		for _, suffix := range []string{
			".rw2", ".jpg", "-DxO.dng", "-HDR.dng", ".dng", "-x.jxl", "-y.jxl", "_final.tif", "-é.heic", ".webp", "-x.png",
		} {
			if suffix == ".rw2" && random.IntN(10) == 0 || suffix != ".rw2" && random.IntN(9) > 0 {
				continue
			}
			photo.Name = stem + suffix
			photo.Modified = time.Date(2026, 1, 1+random.IntN(3), 0, 0, 0, 0, time.UTC)
			asset := photo.JSON()
			assets = append(assets, asset)
			ids = append(ids, asset["id"].(string))
		}
		if len(ids) > 1 && random.IntN(2) == 0 {
			stacks = append(stacks, immichtest.Stack{ID: "s" + stem, Cover: pick(random, ids...), Assets: ids})
		}
	}
	random.Shuffle(len(assets), func(i, j int) { assets[i], assets[j] = assets[j], assets[i] })
	return assets, stacks
}
