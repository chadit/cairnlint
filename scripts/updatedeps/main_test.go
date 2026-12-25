package main_test

import (
	"archive/zip"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/mod/modfile"
	"golang.org/x/mod/semver"
)

// The fixture module every case upgrades, the module some of its versions
// require, and the wait each run asks for.
const (
	modulePath = "example.com/m"
	depPath    = "example.com/dep"
	minAgeDays = "3"
)

// skippedFirstSeen is the line the program logs when the index shows the
// proxy first saw a version after the cutoff.
const skippedFirstSeen = "skipped a version the proxy first saw after the cutoff"

// The pinact module the Makefile pins, the path of each major it publishes,
// and the pin a case starts from and expects unless it names its own.
const (
	pinactModule = "github.com/suzuki-shunsuke/pinact"
	pinactV3     = pinactModule + "/v3"
	pinactV4     = pinactModule + "/v4"
	basePin      = "v3.0.0"
	nextPin      = "v3.1.0"
)

// makefileWith is a Makefile that pins pinact at version among other lines,
// so a case can check the program rewrites the pin and keeps the rest.
func makefileWith(version string) string {
	return "MIN_AGE_DAYS := 3\nPINACT_VERSION := " + version + "\n\nupdate-deps:\n\t@true\n"
}

// indexPageEntries is how many entries the real index, and the program, put
// on one page.
const indexPageEntries = 2000

// Versions several cases start from or expect.
const (
	baseVersion  = "v1.0.0"
	firstVersion = "v0.50.0"
	// fallbackVersion is the version a skipped v0.53.0 falls back to.
	fallbackVersion = "v0.52.0"
	laterVersion    = "v1.2.0"
	baseGo          = "1.21.4"
)

// binaryPath is the updatedeps program TestMain builds, so each case runs it
// the way make update-deps does rather than calling into package main.
var binaryPath string //nolint:gochecknoglobals // written once by TestMain before any test runs

// TestMain builds the updatedeps binary into binaryPath once before any test
// runs and removes it after the last one.
func TestMain(m *testing.M) {
	os.Exit(runWithBinary(m))
}

// runWithBinary builds the binary once for all tests. It returns the exit
// code instead of exiting, so the deferred cleanup still runs.
func runWithBinary(m *testing.M) int {
	dir, err := os.MkdirTemp("", "updatedeps-bin-")
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "E: create binary dir: %v\n", err)

		return 1
	}

	defer func() { _ = os.RemoveAll(dir) }()

	binaryPath = filepath.Join(dir, "updatedeps")

	build := exec.CommandContext(context.Background(), "go", "build", "-o", binaryPath, ".")
	build.Stderr = os.Stderr

	if err := build.Run(); err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "E: build updatedeps: %v\n", err)

		return 1
	}

	return m.Run()
}

// fixtureVersion is one version the fixture proxy serves. A zero published
// time serves the version with no publish time. requires, when set, is the
// path@version this version's go.mod requires and its source imports.
type fixtureVersion struct {
	published time.Time
	version   string
	requires  string
}

// oldRelease returns a time 30 days ago. That is weeks past the -min-age-days
// wait the tests set, so the moment the program reads the clock cannot change
// a case.
func oldRelease() time.Time { return time.Now().AddDate(0, 0, -30) }

// youngRelease returns a time one day ago. That is still days inside the
// wait, so the moment the program reads the clock cannot change a case.
func youngRelease() time.Time { return time.Now().Add(-24 * time.Hour) }

// at gives every version the same publish time, so a case that mixes ages
// appends the results of several calls.
func at(published time.Time, versions ...string) []fixtureVersion {
	out := make([]fixtureVersion, 0, len(versions))
	for _, version := range versions {
		out = append(out, fixtureVersion{version: version, published: published})
	}

	return out
}

// writeFile writes contents at path, creating its directory.
func writeFile(t *testing.T, path, contents string) {
	t.Helper()

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("create %s: %v", filepath.Dir(path), err)
	}

	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

// infoJSON is the proxy's .info answer for one version.
func infoJSON(release fixtureVersion) string {
	if release.published.IsZero() {
		return fmt.Sprintf(`{"Version":%q}`, release.version)
	}

	return fmt.Sprintf(`{"Version":%q,"Time":%q}`, release.version, release.published.UTC().Format(time.RFC3339))
}

// writeModuleVersions serves a module at each version, with the zip go get
// and go mod tidy download.
func writeModuleVersions(t *testing.T, proxy, modPath string, versions []fixtureVersion) {
	t.Helper()

	if len(versions) == 0 {
		return
	}

	dir := filepath.Join(proxy, modPath, "@v")
	list := make([]string, 0, len(versions))

	for _, release := range versions {
		goMod, source := moduleFiles(modPath, release.requires)
		list = append(list, release.version)
		writeFile(t, filepath.Join(dir, release.version+".info"), infoJSON(release))
		writeFile(t, filepath.Join(dir, release.version+".mod"), goMod)
		writeFile(t, filepath.Join(dir, release.version+".zip"), moduleZip(t, modPath, release.version, goMod, source))
	}

	writeFile(t, filepath.Join(dir, "list"), strings.Join(list, "\n")+"\n")
}

// packageName is the last element of a module path, which names the one
// package each fixture module holds.
func packageName(modPath string) string {
	return modPath[strings.LastIndex(modPath, "/")+1:]
}

// writePinactVersions serves each pinact version under its major's module
// path, and an empty list for the major after the newest, the answer
// proxy.golang.org gives for a path nobody published.
func writePinactVersions(t *testing.T, proxy string, versions []fixtureVersion) {
	t.Helper()

	byMajor := make(map[string][]fixtureVersion, len(versions))

	for _, release := range versions {
		major := semver.Major(release.version)
		byMajor[major] = append(byMajor[major], release)
	}

	var newest int

	for major, releases := range byMajor {
		writeModuleVersions(t, proxy, pinactModule+"/"+major, releases)

		number, err := strconv.Atoi(strings.TrimPrefix(major, "v"))
		if err != nil {
			t.Fatalf("read the major of %s: %v", major, err)
		}

		newest = max(newest, number)
	}

	writeFile(t, filepath.Join(proxy, pinactModule, "v"+strconv.Itoa(newest+1), "@v", "list"), "")
}

// moduleFiles returns a module version's go.mod and its one source file,
// which imports the module requires names so go mod tidy keeps it.
func moduleFiles(modPath, requires string) (string, string) {
	name := packageName(modPath)
	goMod := "module " + modPath + "\n\ngo 1.21\n"
	source := "package " + name + "\n\n// V is a value.\nconst V = 1\n"

	if required, version, ok := strings.Cut(requires, "@"); ok {
		goMod += "\nrequire " + required + " " + version + "\n"
		source = "package " + name + "\n\nimport \"" + required + "\"\n\n// V is a value.\nconst V = " +
			packageName(required) + ".V\n"
	}

	return goMod, source
}

// moduleZip returns a module zip holding go.mod and one source file.
func moduleZip(t *testing.T, modPath, version, goMod, source string) string {
	t.Helper()

	var buf bytes.Buffer

	archive := zip.NewWriter(&buf)
	prefix := modPath + "@" + version + "/"

	for name, contents := range map[string]string{"go.mod": goMod, packageName(modPath) + ".go": source} {
		entry, err := archive.Create(prefix + name)
		if err != nil {
			t.Fatalf("zip %s: %v", name, err)
		}

		if _, err := entry.Write([]byte(contents)); err != nil {
			t.Fatalf("zip %s: %v", name, err)
		}
	}

	if err := archive.Close(); err != nil {
		t.Fatalf("close zip: %v", err)
	}

	return buf.String()
}

// writeGoReleases serves each Go version, such as 1.21.10 or 1.22rc1, the way
// the proxy lists Go releases: as linux-amd64 versions of golang.org/toolchain.
func writeGoReleases(t *testing.T, proxy string, releases []fixtureVersion) {
	t.Helper()

	dir := filepath.Join(proxy, "golang.org", "toolchain", "@v")

	list := make([]string, 0, len(releases))

	for _, release := range releases {
		version := "v0.0.1-go" + release.version + ".linux-amd64"
		list = append(list, version)
		writeFile(t, filepath.Join(dir, version+".info"), infoJSON(fixtureVersion{version: version, published: release.published}))
		writeFile(t, filepath.Join(dir, version+".mod"), "module golang.org/toolchain\n")
	}

	writeFile(t, filepath.Join(dir, "list"), strings.Join(list, "\n")+"\n")
}

// indexRecord is one entry the index stand-in serves: when the proxy first
// saw a module version. A zero seen time is stamped when the stand-in first
// answers past its lag, the way the live index records a version as it is
// fetched.
type indexRecord struct {
	seen    time.Time
	path    string
	version string
}

// indexStandIn is how the stand-in for index.golang.org answers. A nonzero
// status answers every request with that HTTP status. The first lagReads
// reads end before the request time and hold no records.
type indexStandIn struct {
	records  []indexRecord
	status   int
	lagReads int
}

// indexLine is one line of the index feed, spelled as index.golang.org
// spells it.
type indexLine struct {
	Timestamp time.Time `json:"Timestamp"` //nolint:tagliatelle // the module index names its fields in Go style
	Path      string    `json:"Path"`      //nolint:tagliatelle // the module index names its fields in Go style
	Version   string    `json:"Version"`   //nolint:tagliatelle // the module index names its fields in Go style
}

// startIndex serves standIn over HTTP and returns its URL. Each read returns
// the entries at or after since, oldest first, up to limit.
func startIndex(t *testing.T, standIn *indexStandIn) string {
	t.Helper()

	var clock readClock

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if standIn.status != 0 {
			http.Error(w, "index unavailable", standIn.status)

			return
		}

		lagging, recordedAt := clock.next(standIn.lagReads)

		since, sinceErr := time.Parse(time.RFC3339Nano, r.URL.Query().Get("since"))

		limit, limitErr := strconv.Atoi(r.URL.Query().Get("limit"))
		if sinceErr != nil || limitErr != nil {
			http.Error(w, "bad since or limit", http.StatusBadRequest)

			return
		}

		writeFeed(w, indexFeed(standIn, lagging, recordedAt), since, limit)
	}))
	t.Cleanup(server.Close)

	return server.URL
}

// readClock counts the stand-in's reads and holds the time its zero-time
// records are stamped, the first read past the lag.
type readClock struct {
	stamped time.Time
	lock    sync.Mutex
	reads   int
}

// next counts one read and reports whether it is still inside the lag, and
// when the zero-time records were stamped.
func (c *readClock) next(lagReads int) (bool, time.Time) {
	c.lock.Lock()
	defer c.lock.Unlock()

	c.reads++

	lagging := c.reads <= lagReads
	if !lagging && c.stamped.IsZero() {
		c.stamped = time.Now()
	}

	return lagging, c.stamped
}

// indexFeed is the whole feed at one read, oldest first. Past the lag, a live
// entry stamped just after the read stands for the versions the real index
// records every few seconds, so the program finds the feed caught up.
func indexFeed(standIn *indexStandIn, lagging bool, recordedAt time.Time) []indexLine {
	now := time.Now()
	if lagging {
		return []indexLine{{Path: "example.com/live", Version: "v0.0.1", Timestamp: now.Add(-10 * time.Second)}}
	}

	feed := make([]indexLine, 0, len(standIn.records)+1)
	for _, record := range standIn.records {
		feed = append(feed, indexLine{Path: record.path, Version: record.version, Timestamp: cmp.Or(record.seen, recordedAt)})
	}

	feed = append(feed, indexLine{Path: "example.com/live", Version: "v0.0.2", Timestamp: now.Add(2 * time.Second)})
	slices.SortStableFunc(feed, func(a, b indexLine) int { return a.Timestamp.Compare(b.Timestamp) })

	return feed
}

// writeFeed writes the feed's entries at or after since, up to limit, one
// JSON object per line.
func writeFeed(w http.ResponseWriter, feed []indexLine, since time.Time, limit int) {
	encoder := json.NewEncoder(w)

	for _, line := range feed {
		if line.Timestamp.Before(since) || limit == 0 {
			continue
		}

		limit--

		if err := encoder.Encode(line); err != nil {
			return
		}
	}
}

// seenAt returns index records for modPath's versions, all first seen at seen.
func seenAt(seen time.Time, modPath string, versions ...string) []indexRecord {
	out := make([]indexRecord, 0, len(versions))
	for _, version := range versions {
		out = append(out, indexRecord{seen: seen, path: modPath, version: version})
	}

	return out
}

// upgradeCase is a go.mod in, the versions the proxy and the index offer, and
// the go.mod the program must leave.
type upgradeCase struct {
	name        string
	goIn        string
	requireIn   string
	wantGo      string
	wantRequire string
	wantStderr  string
	versions    []fixtureVersion
	depVersions []fixtureVersion
	goReleases  []fixtureVersion
	// pinIn and wantPin are the Makefile's pinact pin before and after, and
	// pinVersions the pinact releases the proxy offers. Empty, they are
	// basePin and one old release of it. makefileIn, when set, replaces the
	// whole Makefile.
	pinIn       string
	wantPin     string
	makefileIn  string
	pinVersions []fixtureVersion
	index       indexStandIn
}

// updateResult is what one run of the program left for the user to see.
type updateResult struct {
	stderr   string
	goLine   string
	require  string
	makefile string
	code     int
}

// runUpdate writes the case's proxy and module, runs the program from the
// module root with -min-age-days against the case's index stand-in, and reads
// back the go.mod it left. The proxy is a file:// URL with no fallback, so
// nothing reaches the network, and GOTOOLCHAIN=local keeps go from fetching a
// toolchain.
func runUpdate(t *testing.T, testCase *upgradeCase) updateResult {
	t.Helper()

	root := t.TempDir()
	proxy := filepath.Join(root, "proxy")
	app := filepath.Join(root, "app")

	writeModuleVersions(t, proxy, modulePath, testCase.versions)
	writeModuleVersions(t, proxy, depPath, testCase.depVersions)
	writeGoReleases(t, proxy, testCase.goReleases)

	pinVersions := testCase.pinVersions
	if pinVersions == nil {
		pinVersions = at(oldRelease(), basePin)
	}

	writePinactVersions(t, proxy, pinVersions)
	writeFile(t, filepath.Join(app, "Makefile"), cmp.Or(testCase.makefileIn, makefileWith(cmp.Or(testCase.pinIn, basePin))))
	writeFile(t, filepath.Join(app, "go.mod"),
		"module example.com/app\n\ngo "+testCase.goIn+"\n\nrequire "+modulePath+" "+testCase.requireIn+"\n")
	writeFile(t, filepath.Join(app, "app.go"), "package app\n\nimport \"example.com/m\"\n\n// V forwards.\nconst V = m.V\n")

	env := append(os.Environ(),
		"GOPROXY=file://"+filepath.ToSlash(proxy), "GOSUMDB=off", "GOFLAGS=-modcacherw",
		"GOMODCACHE="+filepath.Join(root, "modcache"), "GOTOOLCHAIN=local", "GOWORK=off",
		"GONOPROXY=", "GOPRIVATE=", "GONOSUMDB=", "GOINSECURE=")

	// A checked-in module has a go.sum, which the program's go commands need.
	tidy := exec.CommandContext(t.Context(), "go", "mod", "tidy")
	tidy.Dir, tidy.Env = app, env

	if out, err := tidy.CombinedOutput(); err != nil {
		t.Fatalf("prepare go.sum: %v\n%s", err, out)
	}

	cmd := exec.CommandContext(t.Context(), binaryPath, "-min-age-days", minAgeDays,
		"-index", startIndex(t, &testCase.index))
	cmd.Dir, cmd.Env = app, env

	var stderr bytes.Buffer

	cmd.Stderr = &stderr

	var code int

	err := cmd.Run()

	exitErr, exited := errors.AsType[*exec.ExitError](err)
	if err != nil && !exited {
		t.Fatalf("start updatedeps: %v", err)
	}

	if exited {
		code = exitErr.ExitCode()
	}

	result := readResult(t, filepath.Join(app, "go.mod"), stderr.String(), code)

	makefile, err := os.ReadFile(filepath.Join(app, "Makefile"))
	if err != nil {
		t.Fatalf("read Makefile: %v", err)
	}

	result.makefile = string(makefile)

	return result
}

// readResult parses the go.mod the run left.
func readResult(t *testing.T, path, stderr string, code int) updateResult {
	t.Helper()

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read go.mod: %v", err)
	}

	parsed, err := modfile.Parse(path, data, nil)
	if err != nil {
		t.Fatalf("parse go.mod: %v\n%s", err, data)
	}

	result := updateResult{stderr: stderr, code: code, goLine: parsed.Go.Version}

	for _, req := range parsed.Require {
		if req.Mod.Path == modulePath {
			result.require = req.Mod.Version
		}
	}

	return result
}

// checkUpgrade runs one case and compares the go.mod it left.
func checkUpgrade(t *testing.T, testCase *upgradeCase) {
	t.Helper()

	got := runUpdate(t, testCase)
	if got.code != 0 {
		t.Fatalf("exit code %d, want 0; stderr:\n%s", got.code, got.stderr)
	}

	if got.require != testCase.wantRequire || got.goLine != testCase.wantGo {
		t.Errorf("go.mod has go %s and %s %s, want go %s and %s; stderr:\n%s",
			got.goLine, modulePath, got.require, testCase.wantGo, testCase.wantRequire, got.stderr)
	}

	if want := makefileWith(cmp.Or(testCase.wantPin, basePin)); got.makefile != want {
		t.Errorf("Makefile is\n%s\nwant\n%s\nstderr:\n%s", got.makefile, want, got.stderr)
	}

	if !strings.Contains(got.stderr, testCase.wantStderr) {
		t.Errorf("stderr lacks %q:\n%s", testCase.wantStderr, got.stderr)
	}
}

func TestModuleUpgrades(t *testing.T) {
	t.Parallel()

	old, young := oldRelease(), youngRelease()

	cases := []upgradeCase{
		{
			name:      "newest old-enough version when newer ones are too young",
			requireIn: firstVersion, wantRequire: fallbackVersion, wantStderr: "v0.53.0",
			versions: append(at(old, firstVersion, "v0.51.0", fallbackVersion), at(young, "v0.53.0")...),
		},
		{
			name:      "nothing newer is old enough",
			requireIn: baseVersion, wantRequire: baseVersion,
			versions: append(at(old, baseVersion), at(young, "v1.1.0", laterVersion)...),
		},
		{
			name:      "already at the newest version",
			requireIn: laterVersion, wantRequire: laterVersion,
			versions: at(old, "v1.1.0", laterVersion),
		},
		{
			name:      "missing time on a version that outranks the pick",
			requireIn: baseVersion, wantRequire: baseVersion, wantStderr: laterVersion,
			versions: append(at(old, baseVersion, "v1.1.0"), at(time.Time{}, laterVersion)...),
		},
		{
			name:      "missing time below the pick does not matter",
			requireIn: baseVersion, wantRequire: laterVersion,
			versions: append(at(old, baseVersion, laterVersion), at(time.Time{}, "v1.1.0")...),
		},
		{
			name:      "pre-release is not picked over a release",
			requireIn: baseVersion, wantRequire: "v1.1.0",
			versions: at(old, baseVersion, "v1.1.0", "v1.2.0-rc.1"),
		},
		{
			name:      "pre-release with no release newer than current stays put",
			requireIn: baseVersion, wantRequire: baseVersion,
			versions: at(old, baseVersion, "v1.1.0-rc.1"),
		},
		{
			name:      "pre-release is picked when the module has no releases",
			requireIn: "v0.1.0-alpha", wantRequire: "v0.1.0-beta",
			versions: at(old, "v0.1.0-alpha", "v0.1.0-beta"),
		},
	}

	for _, testCase := range cases {
		testCase.goIn, testCase.wantGo = baseGo, baseGo

		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			checkUpgrade(t, &testCase)
		})
	}
}

// TestGoDirectiveUpgrades checks how Go versions order against each other:
// patch numbers compare as numbers, a two-part version sits above the patch
// releases before it, and release candidates and betas order as pre-releases.
// Every target stays at or below the toolchain running the test, since
// GOTOOLCHAIN=local cannot move go.mod past it.
func TestGoDirectiveUpgrades(t *testing.T) {
	t.Parallel()

	old := oldRelease()

	cases := []upgradeCase{
		{
			name: "patch releases order as numbers and a release candidate is skipped",
			goIn: baseGo, wantGo: "1.21.10",
			goReleases: at(old, "1.21.9", "1.21.10", "1.22rc1"),
		},
		{
			name: "a two-part version orders above older patch releases",
			goIn: baseGo, wantGo: "1.22",
			goReleases: at(old, "1.21.13", "1.22"),
		},
		{
			name: "a release candidate orders above a beta when there are only pre-releases",
			goIn: baseGo, wantGo: "1.22rc1",
			goReleases: at(old, "1.22beta2", "1.22rc1"),
		},
		{
			name: "a three-part .0 directive is the starting point",
			goIn: "1.21.0", wantGo: "1.21.1",
			goReleases: at(old, "1.21.0", "1.21.1"),
		},
		{
			name: "a Go release is dated without the index because the index does not record the toolchain",
			goIn: baseGo, wantGo: "1.21.5",
			goReleases: at(old, "1.21.5"),
			index:      indexStandIn{status: http.StatusServiceUnavailable},
		},
		{
			name: "a newer Go release inside the wait is left alone",
			goIn: baseGo, wantGo: baseGo,
			goReleases: at(youngRelease(), "1.21.5"),
		},
	}

	for _, testCase := range cases {
		testCase.requireIn, testCase.wantRequire = baseVersion, baseVersion
		testCase.versions = at(old, baseVersion)

		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			checkUpgrade(t, &testCase)
		})
	}
}

// TestIndexFirstSeen checks the second gate: a version whose commit time is
// old enough is still skipped when the index shows the proxy first saw it
// after the cutoff, because a publisher can push a tag on an old commit.
func TestIndexFirstSeen(t *testing.T) {
	t.Parallel()

	old, young := oldRelease(), youngRelease()
	versions := at(old, firstVersion, "v0.51.0", fallbackVersion, "v0.53.0")

	// filler fills the first page with other modules, so the young entry is
	// only on the second.
	filler := make([]indexRecord, 0, indexPageEntries)
	for i := range indexPageEntries {
		filler = append(filler, indexRecord{
			seen: young.Add(-time.Duration(indexPageEntries-i) * time.Second), path: "example.com/filler", version: fmt.Sprintf("v0.0.%d", i),
		})
	}

	cases := []upgradeCase{
		{
			name:      "first seen after the cutoff is skipped for the newest older version",
			requireIn: firstVersion, wantRequire: fallbackVersion, wantStderr: skippedFirstSeen,
			versions: versions,
			index:    indexStandIn{records: seenAt(young, modulePath, "v0.53.0")},
		},
		{
			name:      "first seen before the cutoff is taken",
			requireIn: firstVersion, wantRequire: "v0.53.0",
			versions: versions,
			index:    indexStandIn{records: seenAt(time.Now().AddDate(0, 0, -4), modulePath, "v0.53.0")},
		},
		{
			name:      "first seen after the cutoff on the second index page is skipped",
			requireIn: firstVersion, wantRequire: fallbackVersion, wantStderr: skippedFirstSeen,
			versions: versions,
			index:    indexStandIn{records: append(filler, seenAt(young, modulePath, "v0.53.0")...)},
		},
		{
			name:      "an index that ends before the fetches is read again until it records them",
			requireIn: firstVersion, wantRequire: fallbackVersion, wantStderr: "reading it again",
			versions: versions,
			index:    indexStandIn{records: seenAt(time.Time{}, modulePath, "v0.53.0"), lagReads: 1},
		},
		{
			name:      "a move that pulls in a version first seen after the cutoff is undone",
			requireIn: baseVersion, wantRequire: baseVersion, wantStderr: depPath + "@v1.1.0",
			versions: []fixtureVersion{
				{version: baseVersion, published: old},
				{version: laterVersion, published: old, requires: depPath + "@v1.1.0"},
			},
			depVersions: at(old, "v1.1.0"),
			index:       indexStandIn{records: seenAt(young, depPath, "v1.1.0")},
		},
	}

	for _, testCase := range cases {
		testCase.goIn, testCase.wantGo = baseGo, baseGo

		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			checkUpgrade(t, &testCase)
		})
	}
}

// TestIndexUnavailable checks that a run whose index read fails stops with
// an error and leaves the version where it was, since a version the index
// cannot date might be one the proxy first saw minutes ago.
func TestIndexUnavailable(t *testing.T) {
	t.Parallel()

	got := runUpdate(t, &upgradeCase{
		goIn: baseGo, requireIn: firstVersion,
		versions: at(oldRelease(), firstVersion, "v0.51.0"),
		index:    indexStandIn{status: http.StatusServiceUnavailable},
	})

	if got.code == 0 {
		t.Errorf("exit code 0, want a failure; stderr:\n%s", got.stderr)
	}

	if got.require != firstVersion {
		t.Errorf("go.mod has %s %s, want v0.50.0 left in place", modulePath, got.require)
	}

	if !strings.Contains(got.stderr, "read the module index") {
		t.Errorf("stderr lacks the index failure:\n%s", got.stderr)
	}
}

// TestPinactPin checks the Makefile's pinact pin moves under the same rule as
// a go.mod requirement, through both gates, and that only its line changes.
func TestPinactPin(t *testing.T) {
	t.Parallel()

	old, young := oldRelease(), youngRelease()

	cases := []upgradeCase{
		{
			name:  "the pin moves to the newest release old enough and skips a younger one",
			pinIn: basePin, wantPin: nextPin, wantStderr: "newest version is inside the wait",
			pinVersions: append(at(old, basePin, nextPin), at(young, "v3.2.0")...),
		},
		{
			name:  "a release first seen after the cutoff is skipped for the one before it",
			pinIn: basePin, wantPin: nextPin, wantStderr: skippedFirstSeen,
			pinVersions: at(old, basePin, nextPin, "v3.2.0"),
			index:       indexStandIn{records: seenAt(young, pinactV3, "v3.2.0")},
		},
		{
			name:  "a newer major old enough is taken and the pin names it",
			pinIn: basePin, wantPin: "v4.0.0",
			pinVersions: at(old, basePin, nextPin, "v4.0.0"),
		},
		{
			name:  "a newer major first seen after the cutoff is skipped for the newest version of the major before",
			pinIn: basePin, wantPin: nextPin, wantStderr: pinactV4 + "@v4.0.0",
			pinVersions: at(old, basePin, nextPin, "v4.0.0"),
			index:       indexStandIn{records: seenAt(young, pinactV4, "v4.0.0")},
		},
		{
			name:  "a newer release with no publish time holds the pin and is logged",
			pinIn: basePin, wantPin: basePin, wantStderr: "no publish time found: v3.2.0",
			pinVersions: append(at(old, basePin, nextPin), at(time.Time{}, "v3.2.0")...),
		},
	}

	for _, testCase := range cases {
		testCase.goIn, testCase.wantGo = baseGo, baseGo
		testCase.requireIn, testCase.wantRequire = baseVersion, baseVersion
		testCase.versions = at(old, baseVersion)

		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			checkUpgrade(t, &testCase)
		})
	}
}

// TestPinactPinMissing checks that a Makefile without the pin fails the run
// rather than letting update-deps run a pinact nothing dates.
func TestPinactPinMissing(t *testing.T) {
	t.Parallel()

	makefile := "MIN_AGE_DAYS := 3\n"
	got := runUpdate(t, &upgradeCase{
		goIn: baseGo, requireIn: baseVersion,
		versions:   at(oldRelease(), baseVersion),
		makefileIn: makefile,
	})

	if got.code == 0 {
		t.Errorf("exit code 0, want a failure; stderr:\n%s", got.stderr)
	}

	if !strings.Contains(got.stderr, "the Makefile pins no version: PINACT_VERSION") {
		t.Errorf("stderr lacks the missing pin:\n%s", got.stderr)
	}

	if got.makefile != makefile {
		t.Errorf("Makefile is\n%s\nwant it unchanged", got.makefile)
	}
}
