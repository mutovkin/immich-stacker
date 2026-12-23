package main

import (
	"bytes"
	"encoding/json/v2"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mutovkin/immich-stacker/internal/immichtest"
)

// program is one version of the tool. It returns its output and exit code as one text.
type program func(t *testing.T, args ...string) string

func goVersion(t *testing.T, args ...string) string {
	t.Helper()
	var stdout, stderr strings.Builder
	code := run(args, &stdout, &stderr)
	return fmt.Sprintf("%s--- errors\n%s--- exit code %d\n", &stdout, &stderr, code)
}

func pythonVersion(t *testing.T, args ...string) string {
	t.Helper()
	var stdout, stderr bytes.Buffer
	args = append([]string{"../../immich-stack.py"}, args...)
	command := exec.CommandContext(t.Context(), "python3", args...) //nolint:gosec // options of this test
	command.Stdout, command.Stderr = &stdout, &stderr
	err := command.Run()
	if _, exited := errors.AsType[*exec.ExitError](err); err != nil && !exited {
		t.Fatal(err)
	}
	text := plainCounts(stdout.String())
	return fmt.Sprintf("%s--- errors\n%s--- exit code %d\n", text, &stderr, command.ProcessState.ExitCode())
}

var (
	countLine = regexp.MustCompile(`(?m)^(stack sizes|cover by kind|plan  |applied:|undo:|    \d{8}-|  \[conflict\] existing).*$`)
	brackets  = strings.NewReplacer("{", "", "}", "", "[", "", "]", "", "'", "")
)

// plainCounts writes Python dictionaries and lists the way the Go version prints them.
func plainCounts(text string) string {
	text = countLine.ReplaceAllStringFunc(text, func(line string) string {
		if rest, ok := strings.CutPrefix(line, "  [conflict] "); ok {
			return "  [conflict] " + brackets.Replace(rest)
		}
		line = brackets.Replace(line)
		if strings.HasSuffix(line, "  ") {
			line += "none"
		}
		return line
	})
	return strings.ReplaceAll(text, "; the script would pick", "; this tool would pick")
}

func needPython(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("python3"); err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("python3 is needed in CI")
		}
		t.Skip("python3 is not installed")
	}
}

// scenario applies a plan, applies it again and undoes it. It returns everything that can
// be seen from outside: output, changing requests, the journal and the remaining stacks.
func scenario(t *testing.T, applying, undoing program, failOn int) string {
	t.Helper()
	server := immichtest.New(immichtest.Library())
	if failOn > 0 {
		server.FailChange(failOn)
	}
	web := httptest.NewServer(server)
	defer web.Close()
	journals := t.TempDir()
	options := []string{"--url", web.URL, "--key-file", keyFile(t, immichtest.Key), "--library-id", "photos", "--show", "1000"}
	apply := append(slices.Clone(options), "--apply", "--fix-covers", "--journal-dir", journals)

	var b strings.Builder
	section := func(name, text string) { fmt.Fprintf(&b, "=== %s\n%s", name, text) }
	section("dry run", applying(t, options...))
	if n := len(server.Changes()); n != 0 {
		t.Fatalf("a dry run sent %d changing requests", n)
	}
	section("apply", applying(t, apply...))
	files, err := filepath.Glob(filepath.Join(journals, "*.jsonl"))
	if err != nil || len(files) != 1 {
		t.Fatalf("journals = %q, %v; want one", files, err)
	}
	section("journal", readJournal(t, files[0]))
	if failOn == 0 {
		section("second apply", applying(t, apply...))
	}
	section("undo", undoing(t, append(slices.Clone(options), "--undo", files[0])...))
	section("requests", strings.Join(server.Changes(), "\n")+"\n")
	section("stacks", stackList(server))
	return strings.ReplaceAll(b.String(), files[0], "JOURNAL")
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
	_, requests, _ := strings.Cut(scenario(t, goVersion, goVersion, 0), "=== requests\n")
	lines := strings.Split(requests, "\n")
	if !strings.HasPrefix(lines[secondDelete-1], "DELETE ") || !strings.HasPrefix(lines[regroupCreate-1], "POST ") {
		t.Errorf("requests %d and %d are %q", secondDelete, regroupCreate, lines[secondDelete-1:regroupCreate])
	}
}

func TestBothVersionsBehaveTheSame(t *testing.T) {
	t.Parallel()
	needPython(t)
	for _, failOn := range []int{0, secondDelete, regroupCreate} {
		t.Run(fmt.Sprintf("failing request %d", failOn), func(t *testing.T) {
			t.Parallel()
			want := scenario(t, pythonVersion, pythonVersion, failOn)
			wantSame(t, "Go", scenario(t, goVersion, goVersion, failOn), want)
			wantSame(t, "Go undoes Python", scenario(t, pythonVersion, goVersion, failOn), want)
			wantSame(t, "Python undoes Go", scenario(t, goVersion, pythonVersion, failOn), want)
		})
	}
}

func TestBothVersionsAgreeOnRandomLibraries(t *testing.T) {
	t.Parallel()
	needPython(t)
	for seed := range uint64(24) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			t.Parallel()
			web := httptest.NewServer(immichtest.New(randomLibrary(seed)))
			defer web.Close()
			options := []string{"--url", web.URL, "--key-file", keyFile(t, immichtest.Key), "--show", "100000"}
			wantSame(t, "report", goVersion(t, options...), pythonVersion(t, options...))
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
