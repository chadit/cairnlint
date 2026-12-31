# cairnlint

Custom Go static analysis tool built on
`golang.org/x/tools/go/analysis`. Standard analyzers
plus an agent-only tier for AI-assisted code review.
Covers scope-aware checks, loop-body rules, expression
patterns, and code quality enforcement. Generated files
are skipped: `.pb.go`, anything under `/gen/`, and files
whose `// Code generated ... DO NOT EDIT.` header sits
before the package clause. A file whose positions a
`//line` directive redirects to another Go file, as
cmd/cgo output does, is judged by that file's header,
so hand-written cgo sources are still checked.

## Install

```bash
go install github.com/chadit/cairnlint@latest
```

Or from a local checkout:

```bash
git clone git@github.com:chadit/cairnlint.git
cd cairnlint
go install .
```

Both put the `cairnlint` binary in `$GOBIN`
(usually `~/go/bin/`).

## Usage

```bash
# Analyze all packages in the current module
cairnlint ./...

# Single package
cairnlint ./internal/config/...

# Disable a specific analyzer
cairnlint -noelse=false ./...

# Enable only one analyzer
cairnlint -synctestsleep ./...

# With an explicit build tag
cairnlint -tags=integration ./...

# Auto-discover every build tag in the tree and lint each configuration
cairnlint -tags=auto ./...

# Enable agent mode (heuristic analyzers for LLM triage)
cairnlint --agent ./...

# List every analyzer grouped by category (no analysis performed)
cairnlint --list
```

cairnlint resolves packages relative to the caller's
working directory. Run it from any Go module root.

### Build tags

Files behind `//go:build <tag>` are invisible to the
analysis framework unless the tag is set. Two flags
handle the usual cases.

`-tags=<value>` forwards the tag into `GOFLAGS` so
`go/packages` sees it when loading. It overrides a
`-tags` already in `GOFLAGS`, as it would for the go
command. Use this when you know exactly which tag you
want:

```bash
cairnlint -tags=integration ./test/integration/...
```

`-tags=auto` scans every `.go` file under the
target patterns, extracts user-defined build tags from
`//go:build` and `// +build` lines, then runs cairnlint
once per tag plus a default-build pass. Duplicate
lines across passes collapse, separately for stdout
and stderr. A pass that fails to load sets the exit
code even when other passes report findings; otherwise
the exit code is 3 when any pass reports findings.
This is what you want in a full lint
script that should catch every issue regardless of tag:

```bash
cairnlint -tags=auto ./...
```

GOOS, GOARCH, compiler pseudo-tags (`cgo`, `race`,
`msan`, …), and `go1.N` version gates are filtered out
of auto-discovery since they are not user tags.
`testdata/`, `vendor/`, `node_modules/`, and hidden
directories are skipped during the scan.

## Agent Mode

cairnlint has a second tier of analyzers designed for
AI-assisted code review. These produce heuristic-based
diagnostics that have a higher false-positive rate than
the standard set. An LLM can read the output, check
usage patterns, and decide what's a real issue. A human
would find the noise distracting.

When agent mode is active, agent diagnostics are written
to a temp file at `$TMPDIR/cairnlint-agent-<PID>.txt`
instead of stderr. The directory is the one Go's
`os.TempDir()` returns: `$TMPDIR` when set, otherwise
`/tmp`. On macOS that's a per-user path under
`/var/folders`. A single summary line is printed to
stderr with the full path:

```text
[agent] heuristic findings written to $TMPDIR/cairnlint-agent-12345.txt
```

cairnlint can't delete that file itself, since the caller
reads it after the run exits. Instead, every agent-mode
run first removes the `cairnlint-agent-<PID>.txt` files
in that directory that are more than a day old, and
silently skips any it can't remove.

The file is readable only by its owner (mode 0600). On
Linux and macOS, cairnlint also refuses anything at that
path other than a regular file, such as a symlink or a
FIFO someone else planted there.

Standard diagnostics still go to stderr as usual. A run
with no agent findings writes no file. If the temp file
can't be written, agent diagnostics fall back to stderr.

### Enabling agent mode

There are three ways to enable it. Use whichever fits
your setup.

#### Pass the --agent flag

```bash
cairnlint --agent ./...
```

Works with any tool or script. The flag is stripped
before the analysis framework parses its own flags.

#### Auto-detection via environment variables

cairnlint checks for environment variables set by
popular AI coding tools. If any are present, agent
mode turns on automatically with no flag needed.

| Tool | Env var |
| ---- | ---- |
| Emerging standards | `AI_AGENT`, `AGENT` |
| Claude Code | `CLAUDECODE` |
| Codex CLI | `CODEX_SANDBOX`, `CODEX_THREAD_ID` |
| Gemini CLI | `GEMINI_CLI` |
| Cursor | `CURSOR_AGENT` |
| Qwen Code | `QWEN_CODE` |
| Goose | `GOOSE_TERMINAL` |
| Cline | `CLINE_ACTIVE` |
| Augment Code | `AUGMENT_AGENT` |
| TRAE AI | `TRAE_AI_SHELL_ID` |
| OpenCode | `OPENCODE_CLIENT` |
| Any tool | `CAIRNLINT_AGENT` |

#### Set `CAIRNLINT_AGENT=1` for tools without auto-detection

Some tools (Aider, Continue.dev, Windsurf) don't set
identifying environment variables. For these, set
`CAIRNLINT_AGENT=1` in the tool's configuration:

```bash
# In your shell profile, tool config, or CI env
export CAIRNLINT_AGENT=1
```

### Setting env vars in specific tools

**Claude Code** already sets `CLAUDECODE=1` by default,
so auto-detection works out of the box. No setup needed.

**Codex CLI** sets `CODEX_SANDBOX` and `CODEX_THREAD_ID`
for every subprocess. Auto-detection works automatically.

**Gemini CLI** sets `GEMINI_CLI=1` in shell commands.
Auto-detection works automatically.

**Cursor** sets `CURSOR_AGENT=1`. Auto-detection works
automatically.

**Aider** does not set any identifying env vars. Add
this to your `.env` file or shell profile:

```bash
export CAIRNLINT_AGENT=1
```

**Continue.dev** does not set identifying env vars. Set
the variable in your Continue config or shell:

```bash
export CAIRNLINT_AGENT=1
```

**CI/CD pipelines** can set `CAIRNLINT_AGENT=1` when
cairnlint runs as part of an AI-powered review step, or
pass `--agent` directly.

### How the LLM uses agent output

The LLM's workflow looks like this:

1. Run `cairnlint ./...` (agent mode activates via env
   or flag)
2. See the stderr summary: `[agent] heuristic findings
   written to $TMPDIR/cairnlint-agent-<PID>.txt`
3. Read the file to see full diagnostics. It stays until
   an agent-mode run more than a day later removes it
4. For each finding, check whether the flagged symbol has
   legitimate non-test consumers (e.g. `rg "SymbolName"
   --type go --glob '!*_test.go'`)
5. Report genuine issues, dismiss false positives

### Agent-only analyzers (6)

| Analyzer | What it flags |
| ---- | ---- |
| `agentexportedintestfile` | Exported decls in augmented `_test.go` files |
| `aibuzzwords` | AI-flavored vocabulary, hedging, and clichés in comments |
| `agentstubbody` | Functions whose body does nothing their name or doc claims |
| `agentloneimpl` | Interfaces with exactly one implementing type in the module |
| `agentpassthrough` | Forward-only methods and types whose every method forwards |
| `agentloneparam` | Parameters given the same constant at every call site |

`agentexportedintestfile` flags exported func, var,
const, and type declarations in same-package test files
(package `foo`, not `foo_test`). Skips framework
functions: TestXxx, BenchmarkXxx, FuzzXxx, ExampleXxx,
TestMain.

`aibuzzwords` scans comments for vocabulary that the
writing-style rules forbid across five categories:
buzzwords, hedging phrases, formal transitions, clichéd
openers, and preachy universal statements.

Example words from each category (kept in a code fence so
the lint scanner skips them when reading this file):

```text
buzzwords:           delve, robust, leverage
hedging:             generally speaking, it is worth noting
formal transitions:  furthermore, moreover
clichés:             in today's world, at its core
preachy universals:  we all, everyone knows
```

Hit rate is high in technical prose, so this analyzer is
agent-only. An LLM can dismiss legitimate uses of common
words like the ones above without bothering a human
reviewer.

`agentstubbody` flags functions whose body does nothing
its name or doc claims: an empty body under a descriptive
doc, a lone return of a canned value (nil, a literal, or
a canned error), or a "not implemented" sentinel. These
compile and pass the standard linters, so only a reader
catches the gap. A no-param, no-doc no-op (interface
satisfier, null object) is left alone. So is a documented
empty body that has a receiver or a parameter, names none
of them (each is unnamed or `_`), and says in its comment
that it does nothing, such as "does nothing", "is a
no-op", or "has no effect". Other wording, such as
"records nothing", is still reported. The rest is for an
LLM to confirm or dismiss.

`agentloneimpl` flags an interface that exactly one type
in its module implements, when that type is in the
interface's own package. An interface written for one
implementation carries a generality nothing uses: the
concrete type can go into the signature instead, which
removes the interface, any compile-time assertion, and
the indirection at every call site. A pass sees only its
own package and the packages it imports, so the analyzer
type-checks every package of the module once per run,
test files included, under the run's GOOS, GOARCH, and
build tags. That happens whatever package directories
the command line names, so a run over one package still
counts a type in a package that imports it. A package
the command line names by its files, such as
`cairnlint store/store.go`, is not checked, because the
go command reports no module for it. A type in any other
package of the module that implements the interface,
through its own methods or ones it gets by embedding,
clears the finding. An interface with no implementing
type in its own package is not reported, since there is
no concrete type there to put in its place. Types from
outside the module, such as the standard library's, are
not counted. In GOPATH mode the count covers the `src`
directory the package sits under. The external test
package (`package foo_test`) in the same directory is
also read without type checking, skipping files the
build leaves out. A type there clears the finding when
it has every method of the interface with the same name
and the same number of parameters and results, even
when the types differ. Methods the type gets by
embedding count for this match when the embedded type is
declared in those same test files or belongs to the
package under test, such as the interface itself. An
interface with an unexported method is never cleared by
this match, since no type outside its package can
declare that method. The plain variant of a package
that has in-package `_test.go` files is skipped, because
the augmented variant sees any double declared there.

`agentpassthrough` flags methods whose body is a single
call forwarding every parameter onward, and reports at
the type instead when a one-field struct's whole method
set forwards. Fowler calls the type-level shape a Middle
Man. A forwarder is not reported when an interface the
type implements declares that method and the inner value
does not implement that interface, because the inner
value cannot stand in for the wrapper. It is still
reported when the inner value implements that interface
too. The interfaces checked are the predeclared `error`
and the named ones declared in the package and in the
packages it imports, the standard library included.
A method with no parameters that calls a method on an
unexported field of its own receiver gets no method
finding, because callers in other packages cannot reach
that field. It still counts toward the type-level report.
Other thin forwarding is
sometimes the point (an adapter at a package boundary),
so the analyzer reports the shape and leaves the reason
to the LLM.

`agentloneparam` flags a parameter given the same
constant at every call site in the package. A parameter
with one value is a choice nothing makes: the branch it
selects never varies, so the parameter, the argument at
each call site, and the unreachable half of the body come
out together. Only unexported callees with two or more
call sites are considered, and a callee whose name is
ever used as a value is skipped because its arguments are
then invisible. `unparam` reports the same finding once
a callee has four or more call sites, but it skips a
callee with two or three call sites, and it skips a
callee whose body is a stub at any count; revive's
`unused-parameter` covers only the case where the body
ignores the parameter outright.

### Adding a new agent-only analyzer

1. Create `analyzers/agent_<name>.go` with a constructor
   function
2. Create `analyzers/agent_<name>_test.go` using
   `findAgentAnalyzer` and `analysistest.Run`
3. Create `analyzers/testdata/src/<name>/` with fixture
   files containing `// want` comments
4. Register in `analyzers/agentmode.go` `AgentOnly()`
5. Add a row to the agent-only table above and bump the
   count in its heading
6. Run `go test ./analyzers/` and `go build .`

## Suppressing Diagnostics

Add a `//nolint` comment on the same line as the
diagnostic to suppress it. The name after `//nolint:`
is the **analyzer name** (e.g., `queryinloop`), not
the tool name. Analyzer names are listed in the tables
in the [Analyzers](#analyzers) section below.

```go
// Suppress a specific analyzer by name.
s := "" //nolint:prefervarzero

// Suppress multiple analyzers on the same line.
s := "" //nolint:prefervarzero,noelse

// Suppress all cairnlint analyzers on this line.
s := "" //nolint
s := "" //nolint:all
```

The directive parser follows golangci-lint. Names are
case-insensitive. Whitespace after the colon and around
commas is ignored. Put an explanation after a second
`//`; anything else after the list becomes part of a
name, so `//nolint:foo reason` suppresses nothing.
`nolint` mentioned mid-sentence is prose, not a
directive. A directive applies only to the file it
appears in.

Common examples:

```go
// Database cleanup that isn't an N+1 pattern.
db.Exec("TRUNCATE TABLE users") //nolint:queryinloop

// Intentional use of context.Background in production code.
db.QueryContext(context.Background(), query) //nolint:dbquerywithbarebackground

// Sentinel error in a file that isn't errors.go.
var ErrNotFound = errors.New("not found") //nolint:sentinelerrors
```

This works in both standalone mode and when running
as a golangci-lint plugin.

**Scope note:** a leading `//nolint` directive
suppresses every line of the node it attaches to. Because
the AST can attach one comment to more than one node
(e.g., a function and its body), suppression occasionally
covers a line or two beyond the most obvious target. The
behavior is always a superset of what a reader expects,
never a subset. If you need tighter scope, put the
directive on the specific line instead.

## golangci-lint Integration

cairnlint can run as a module plugin inside a custom
golangci-lint build.

### 1. Create `.custom-gcl.yml`

```yaml
version: v2.11.4
plugins:
  - module: 'github.com/chadit/cairnlint'
    import: 'github.com/chadit/cairnlint/plugin'
```

For local development, use a path reference:

```yaml
version: v2.11.4
plugins:
  - module: 'github.com/chadit/cairnlint'
    path: '/path/to/cairnlint'
```

### 2. Build custom golangci-lint

```bash
golangci-lint custom
```

This produces a `custom-gcl` binary with cairnlint
built in.

### 3. Configure `.golangci.yml`

```yaml
version: "2"

linters:
  enable:
    - cairnlint
  settings:
    custom:
      cairnlint:
        type: "module"
        description: "Custom Go analysis rules"
```

### 4. Run

```bash
./custom-gcl run ./...
```

All analyzers run as part of the golangci-lint
pipeline alongside your other linters.

The agent-only analyzers join the set under the same
environment variables the binary detects, so one
environment gives one analyzer set from either entry
point. The `--agent` flag has no plugin counterpart; set
`CAIRNLINT_AGENT=1` instead. Under golangci-lint their
findings go to its normal output rather than the temp
file, because golangci-lint caches each package's issues
and skips the analyzers on a cache hit, so a file written
while they run would be empty on every warm run.

## Testing

```bash
make test          # go test -race -count=1 ./... (matches CI)
make test-fast     # same tests without -race for quick local loops
make help          # list every target
```

Tests use `analysistest.Run` with fixture files in
`analyzers/testdata/src/`. Each fixture contains
`// want` comments marking expected diagnostics.

Run from the module root. The `testdata/` directories
hold fixture code that is loaded by `analysistest.Run`,
not executed; running them directly (e.g. through an
IDE test explorer) can produce spurious failures since
they exist purely as syntactic input for the analyzers.

## cairnlint never edits your source

cairnlint reports findings. It has no mode that rewrites
files, and `-fix` and `-diff` are rejected with exit
status 2 rather than accepted:

```console
$ cairnlint -fix ./...
cairnlint: -fix is not supported; cairnlint reports findings and never edits source
```

The flag check is the visible half. The guarantee is that
`All()` and `AgentOnly()` strip the `SuggestedFixes` field
from every diagnostic before it leaves the package, so no
driver has anything to apply. That covers the golangci-lint
module plugin too, which has its own `--fix` and does not
go through `main`.

This matters because the modernizer analyzers below come
from `golang.org/x/tools` and ship a fix for nearly every
diagnostic. Those fixes are stripped like the rest. To
apply them, run `go fix ./...`, which is the tool designed
to do it.

## Go version awareness

Analyzers that recommend a standard library API stay quiet
when the code being checked cannot use it. The language
version comes from the file's `//go:build go1.N` constraint
when it has one, and from the `go` directive in `go.mod`
otherwise.

So `prefererrorsastype` suggests `errors.AsType` only in
files at `go1.26` or newer, and the Go 1.27 analyzers stay
silent until a module moves to `go 1.27`. Two files in the
same package can get different answers if one carries a
build constraint.

This matters more from Go 1.27 on, because `go test` now
runs the `stdversion` vet check by default. Acting on a
suggestion that names a too-new symbol turns a lint hint
into a vet failure on every later test run.

When the version cannot be determined, the analyzer reports.
Dropping every version-dependent rule on a package the
loader could not place would fail far more quietly than the
occasional suggestion aimed at a version we could not
confirm.

## Analyzers

### Scope-dependent (synctest exemption)

| Analyzer | What it flags |
| ---- | ---- |
| `synctestsleep` | `time.Sleep` in tests outside synctest |
| `synctestsleepwait` | `time.Sleep` then `synctest.Wait` |
| `synctestrealserver` | `httptest.NewServer` inside a synctest bubble |
| `contextbackground` | `context.Background()` where `t.Context()` is in scope (Go 1.24+); a `With*` base is left to `wrappedcontextbackground` |
| `contexttodo` | `context.TODO()` where `t.Context()` is in scope (Go 1.24+) |
| `wrappedcontextbackground` | `context.With*`/`AfterFunc(context.Background())` where `t.Context()` is in scope (Go 1.24+) |

### Loop-body and structural

| Analyzer | What it flags |
| ---- | ---- |
| `deferinloop` | `defer` inside `for` loops |
| `queryinloop` | `db.Query/Exec` and variants in loops |
| `stringconcatinloop` | `s += x` or `s = s + x` in loops |
| `preferbloop` | `b.N` loops in benchmarks that `b.Loop()` can replace |
| `dbquerywithbarebackground` | `db.*Context(ctx.Background())` |
| `noelse` | `if-else` blocks (use early returns) |

### Expression-level

| Analyzer | What it flags |
| ---- | ---- |
| `testunderscoreprefix` | `Test_Foo` naming (empty subject before `_`) |
| `noruntimenumgoroutine` | `runtime.NumGoroutine()` in tests |
| `nogenericerror` | `errors.New("error")` vague messages |
| `noerrstrcontains` | `Contains(err.Error(), ...)` |
| `nopanicinlib` | `panic()` in non-test files outside `main()` and `init()` (a closure there is still flagged) |
| `nocontextinstruct` | `context.Context` as struct field |
| `prefererrorsastype` | `errors.As` (use `errors.AsType`) |
| `preferfmtappendf` | `[]byte(fmt.Sprintf(...))` into `Write` (Fprintf) or spread into `append` (Appendf) |
| `typeassertnocheck` | `x := y.(Type)` without comma-ok |
| `notestifysuites` | `suite.Suite` embedding |
| `prefervarzero` | `s := ""` (use `var s string`) |
| `prefercolonequals` | `var x = v` non-zero init (use `x := v`) |
| `prefercutlast` | `LastIndex` result used as a slice bound |
| `urlclone` | Shallow copies of `url.Values` and `url.URL` |
| `reflectnokindcheck` | `reflect.Type.Fields()`/`NumField()` without Kind |
| `bufferpeekstore` | `Peek()` result used after buffer mutation (SSA) |
| `reflectinloop` | `reflect.ValueOf`/`TypeOf` inside loops |
| `reflectdeepequalscalar` | `reflect.DeepEqual` on scalar operands (use `==`; differing types are always false) |
| `benchreportallocs` | Benchmark missing `b.ReportAllocs()` |
| `benchresettimer` | Setup before a `b.N` loop without `b.ResetTimer()` (`b.Loop()` resets it itself) |
| `buildergrow` | `strings.Builder` in loop without `Grow()` |
| `mapprealloc` | Map populated in loop without capacity hint |
| `literalsize` | Bare literal as an array length or channel capacity, or as a `make` size in tests, except the 0 length in `make([]T, 0, capacity)` |
| `testinlineerror` | `return errors.New("...")` with a string literal in a `_test.go` file, where configs often exclude `err113`; a package-level sentinel, `fmt.Errorf` with `%w`, and a computed message are left alone |
| `dupconstliteral` | Whole string literal equal to a same-package string constant in scope, used as a composite-literal element or value, an assignment, `+=`, or `var` value, a call argument, an `==`/`!=` operand, a `case` label, a `return` value, or an index key |
| `typednilerror` | Typed nil returned as error interface (SSA) |

`dupconstliteral` skips generated files, `_test.go` files,
and `const` declarations. It skips map-literal keys and
matches only whole literals. The constant must be usable at
the literal and must come from the same package, outside a
`_test.go` file. Implicitly repeated constants count.

A constant must be available wherever the literal builds.
Files with identical build lines can share constants. For
files restricted by a platform suffix or cgo, the analyzer
uses only constants that it can match to the same file or
that are available in every build. A constant may refer to
another constant in the package if that constant builds
wherever the referring declaration does.

The analyzer skips constants whose value depends on any of
the following.

- Another package's constant, such as `runtime.GOOS`.
- A word-sized `uint` or `uintptr` value, such as
  `unsafe.Sizeof`.
- The `^` complement of a value of another package's integer
  type.
- A value of another package's floating-point or complex
  type, whose precision can differ between builds.
- An integer value of another package's type that `float32`
  cannot represent exactly. Another build may make that type
  a floating-point type.
- Division (`/`) on a value of another package's type.
  Integer division truncates, but floating-point division
  does not.
- The `+` operator on a value of another package's type.
  Another build may make that type a string, in which case
  `+` concatenates strings.
- A call to `min` or `max` on values of another package's
  type. Strings compare byte by byte.
- A conversion of a `rune` or other integer to another
  package's string type. Another build may make that type an
  integer.
- The `len` or `cap` of an array.

Only untyped constants qualify when the type of the literal
or its destination can change between builds. This includes
parameter types, composite-literal elements and fields,
promoted fields a key selects included, and map index keys.
For assignments and `==` or `!=` comparisons, the analyzer
also checks names used by the target or the other operand.
For a selector there, it checks the receiver's type, even
through a pointer, and the embedded fields and interfaces
the selector passes through. It checks an explicit
conversion or a type assertion only by the type it names,
and a `make` or `new` call only by its type argument. It
checks any other call only by its callee and result type
when the callee fixes that type: a non-generic function, or
a generic one whose results name no type parameter the call
leaves Go to infer. It follows declared types, including the
source type of a defined type. It treats imported aliases as
build-dependent because it sees only one build of the
dependency. Another package's functions, variables, and
struct fields are build-dependent when declared in a file
whose name carries a platform suffix. One limited only by a
`//go:build` line stays with the reviewer. A constant whose
declared type or initializer names a build-dependent type is
skipped.

A generic call parameter inferred as an interface accepts
only an untyped replacement. The same restriction applies
when the callee's type or a name the callee uses can change
between builds, including when a call returns the function
being called. For function literals, only the signature is
checked. If another argument uses a build-dependent name,
only untyped constants qualify for an inferred type
parameter or a `min` or `max` operand. For an inferred type
parameter, that argument counts only when it infers the same
type parameter, or one tied to it. A constraint such as
`S ~[]E` ties `S` to `E`, and so does a generic function
argument whose type parameter fills both, such as
`identity[T any](T) T` passed as the `func(A) B` of
`apply[A, B any]`. When the callback type has build-specific
definitions, a literal whose type is inferred through that
callback accepts only an untyped replacement. A `min` or
`max` operand still counts every other operand.

An `==` or `!=` comparison with an untyped constant accepts
a constant of any string type. If no constant fits the
literal's own type, an explicit conversion can use a
constant it can convert, including when the target is a type
parameter. The source of `copy`, the argument of `len`,
`print`, or `println`, and the spread string in `append`
also accept other string types.

### net/http

| Analyzer | What it flags |
| ---- | ---- |
| `nodefaulthttpclient` | `http.DefaultClient` usage (no timeout) |
| `httpclienttimeout` | `http.Client` composite literal without a `Timeout` field |
| `redundantbodydrain` | `io.Copy(io.Discard, resp.Body)` before Close |
| `httpstatusliteral` | Int literal that net/http names as `http.Status*`, set on, assigned to, or compared (`==`, `!=`, `switch`) with a field or variable its package passes to `WriteHeader`, `http.Error`, `http.Redirect`, or `http.Response.StatusCode` |

`httpstatusliteral` reads where a value goes, not what it is
called. A test that sets `StatusOverride: 404` on a fake
server's struct is flagged when the fake server's package
hands that field to `WriteHeader`, while an SMTP
`Reply{Status: 421}` is left alone. The field and the literal
usually sit in different packages, so the mark travels as an
analysis fact. That makes every cairnlint run type-check its
dependencies from source, the standard library included,
rather than read export data. Only a direct pass marks a
field: after `code := d.StatusOverride` and
`w.WriteHeader(code)`, `code` is marked and `StatusOverride`
is not. A literal passed straight to `WriteHeader`,
`http.Error`, or `http.Redirect` is left to golangci-lint's
`usestdlibvars`.

### Concurrency

| Analyzer | What it flags |
| ---- | ---- |
| `wgaddbeforego` | `wg.Add` before `wg.Go` (double-counts WaitGroup) |
| `gowggo` | `go wg.Go(...)` wrapping (races Add with Wait) |
| `wgdoneinwggo` | `wg.Done()` inside `wg.Go()` closure (double-decrement) |
| `preferwggofanout` | `wg.Add(N)` + N-goroutine loop with `defer wg.Done()` |
| `tickerleak` | `NewTicker`/`NewTimer` without `defer Stop()` below Go 1.23 |
| `chandirection` | Bidirectional `chan T` in function params |
| `chandirclose` | `close()` on bidirectional channel param |
| `barechanreceive` | A bare `<-ch` in a test that follows a `go` literal sending on another local channel the test has not read yet, so the test hangs if the goroutine ends before `ch` fires. A `select` on both channels, a receive from the result channel itself or from a variable saved from it before the channel was replaced, a `synctest.Test` bubble, a `ch` that a `go` literal started before the receive sends on or closes before any `return` that can end the function holding it, and a `ch` the test sent on or closed first all pass |
| `stmtnoclose` | `db.Prepare` without `defer stmt.Close()` |
| `poolresetbeforeput` | `sync.Pool.Put` without Reset (SSA) |

### Code quality

| Analyzer | What it flags |
| ---- | ---- |
| `commentedcode` | Disabled Go code in comments |
| `discardedcontext` | `_ context.Context` in params |
| `sentinelerrors` | Sentinel errors outside `errors.go` |
| `sqlinjection` | `fmt.Sprintf` with SQL keywords |
| `externaltestpkg` | Internal test package names |
| `noexporttest` | `export_test.go` files |
| `nofortestfunc` | `ForTest`/`ForTesting` suffixes |
| `noaaacomments` | `// Arrange/Act/Assert` comments |
| `noinlinemocks` | Inline `MockFoo` structs in tests |
| `unattributedtodo` | Unowned TODO/FIXME/HACK/XXX |
| `testcryptoinprod` | Test crypto packages in production code |
| `redundanterrnilcheck` | Test `err == nil` assertion made redundant by a following `if` whose body or `else` branch always fails the test when `errors.Is`/`As`/`AsType` on the same `err` finds no match. It stays quiet when the follow-up's init writes `err`, when a `break` or `continue` comes before the failing call, and for negated combinations such as `!a && !b`, `!(a \|\| b)`, or `== false`. A helper that skips the test before the failing call is not seen, so that check is still reported |
| `preferfatalerrgate` | Non-halting `t.Error` in an `errors.Is`/`As`/`AsType` assertion when `err` is used afterward (use `t.Fatal`) |
| `signalhandling` | `main()` with server but no signal handling |
| `nodotimport` | Dot imports (`import . "pkg"`) |
| `contextfirstparam` | `context.Context` not the first parameter |
| `testhelper` | Test helper taking `*testing.T` without `t.Helper()` |
| `tlsconfigrand` | Writes to the deprecated `tls.Config.Rand` field |
| `godebugremoved` | `//go:debug` naming a setting removed in Go 1.27 |
| `namedresultuse` | Named result assigned in the body or returned bare (doc-only names and defer assignment are fine) |
| `paramlimit` | More than 3 domain parameters in a function, method, interface method, or struct field whose type is a func type literal. Func literals, named func types, `_test.go` files, and files under a `mocks/` or `test/` directory at any depth are not checked; `tests/` and `testutil/` still are. Context, one logger (a type whose name ends in `Logger` or that a package named `logger` declares), testing handles, func-typed parameters, and a variadic parameter whose element is a func or a type whose name ends in `Option` do not count. A signature that an outside interface or func type fixes is still reported, so silence it with `//nolint:paramlimit` |
| `singlecallwrapper` | Unexported function, with no receiver and no type parameters, whose whole body is `return pkg.F(...)` where `pkg.F` is a function another package declares, every parameter reaches the call once, unchanged and in order (a variadic one through `...`), and every other argument is a constant, `nil`, or a package-level name. Call `pkg.F` directly at each caller. A function with no parameters, one that changes the result type, one used as a func value, a `//go:linkname` target, and one a file for another platform declares too are not reported. Test files are read too |
| `unreadname` | Reports an unread unexported constant when another constant in its group is read or exported. A blank or comment line separates groups. Skips declarations with `iota` or implicitly repeated values. A run on named `.go` files skips the check, since Go loads only those files and would not see a reader in a sibling file. Also reports unread package-level constants, variables, functions, and types in test files. Exported test names are the gap in golangci-lint's `unused` coverage. Both checks can report unread unexported test names. The check skips methods, `init`, and functions that `go test` runs by name. A sibling initializer counts as a read. A recursive call does not. A store counts as a read, since a benchmark or allocation sink is write-only on purpose. For a test variable such as `var trace = flag.Bool(...)`, assigning the result to `_` preserves registration. Readers can be in sibling tests (including external tests with a dot import), another build variant, or assembly or a header it includes using a `const_<name>` identifier, a struct layout macro (`<type>__size`, `<type>_<field>`), or a package symbol (`·<name>`). A `TEXT` line declares the function it names, so it is not a read. A function or variable a `//go:linkname` or `//go:linknamestd` directive names counts as read. In files outside the current build, a possible reference can keep a name quiet. For an intentional spec table, put `//nolint:unreadname // <spec>` above the group. Under the golangci-lint module plugin, the directive is `//nolint:cairnlint // <spec>`, since golangci-lint matches the plugin's linter name. Run standalone `cairnlint` after editing only external tests or assembly, since golangci-lint can reuse the package's cached result. The same applies to test-only edits with `run.tests: false`. |
| `opennodefer` | File opened with `os.Open` whose plain `Close` sits later in the same statement list and runs whenever execution reaches its statement, with no `defer` or testing `Cleanup` that closes it. A return or panic in between leaks the file. In a loop the message asks for a function around the body, since `deferinloop` reports a `defer` there. Stays quiet when opening the file is the whole operation, and when nothing closes the file. A file that is returned, held in a named result, stored, sent on a channel, or appended is not reported, since something else may own the `Close`. A plain `Close` in a nested block or a function literal does not count, since it may not run. `os.Create`, `os.CreateTemp`, and `os.OpenFile` are not checked |
| `skippedclose` | `x, err := call()` whose plain `x.Close()` runs later in the same statement list, with an exit in between that leaves the list while `x` is open. The report sits on the assignment and names the first such exit. `Close` has to be a method with no parameters, with or without a result. An exit is a `return`, a `break` or `continue` that leaves the list, a `Fatal`, `Fatalf`, `FailNow`, `Skip`, `Skipf`, or `SkipNow` on a testing value, or a testify `require` check. A `break` does not count when `x` is declared outside the loop, since the code after it can still use `x`. The message asks for a `defer` after the error check or a `t.Cleanup` in a test. In a loop it asks for a function around the body, since `deferinloop` reports a `defer` there. A file open for writing can keep its checked `Close` if that path closes it too. Stays quiet when the way to the exit closes `x`, when the exit only runs after that call failed, and for `return f(x)`, `log.Fatal`, and `os.Exit`. An exit inside an `if err == nil` below the call is left alone too, since a test that wants the call to fail exits there. An error discarded with `_` is not followed, so `x, _ := call()` is not reported. As with `opennodefer`, a value with a `defer`, a testing `Cleanup`, or another owner is not reported, and neither is a variable declared outside the function. `os.Open`, `*sql.Stmt`, `*sql.Rows`, `(*zip.File).Open`, `(*smtp.Client).Data`, and a call that takes an `io.Reader` or `io.Writer` are not checked. Review keeps a value in a struct field or a slice, `resp.Body`, a `goto` or a `panic` past the `Close`, and a helper that fails the test. The types do not show an owner whose deferred `Close` releases `x` too, a later call that closes it, or a value that is only in memory, so those are reported. Put `//nolint:skippedclose // <reason>` on them |

### Naming

| Analyzer | What it flags |
| ---- | ---- |
| `selfreceiver` | Receivers named `this`/`self`/`me` |
| `genericpackagename` | Vague package names (`util`, `common`, `helper`) |
| `nogetterprefix` | `Get`/`get` prefix on zero-arg accessors |
| `mixedreceiver` | A type mixing value and pointer receivers |
| `consistentreceivername` | Differing receiver names across a type |
| `longreceivername` | Receiver names longer than two characters, test files included. `this` and `self` are left to `selfreceiver` |
| `constmixedcaps` | Const names with `_` or `k`-prefix |
| `cfgfieldname` | Struct field named exactly `cfg` whose type is written `*Config` or `*<pkg>.Config`, in named and anonymous structs, test files included |

### Documentation style

| Analyzer | What it flags |
| ---- | ---- |
| `emdash` | Em dash (U+2014) in comments |
| `docparamblock` | Javadoc `Parameters:`/`Returns:` blocks in doc comments |
| `doctutorialvoice` | Tutorial voice (`Lets you`, `Use this to`, `Here we`) anywhere in the doc of a top-level declaration, and in other `//` comments where the phrase, with its capital letter, starts a paragraph or follows a sentence that ends in `.`, `!`, or `?`. Those other comments include package docs, struct field and interface method comments, specs inside a group, and comments in function bodies. Their list items, code blocks, and `Deprecated:` paragraphs are skipped. Also function doc sentences opening with `Run`/`Use`/`Call`/`Invoke`/`Execute`, and `go test` lines in test function doc code blocks |
| `teststructuredblock` | `Workflow:`/`Purpose:`/etc. in test doc comments, except `TestMain` |
| `missingfuncdoc` | Functions and methods with no doc comment, exported or not and whatever their size. A comment that is empty, holds only directives such as `//go:noinline`, or has a blank line below it does not count. In `_test.go` files, `Test`, `Benchmark`, `Fuzz`, and `Example` functions and methods whose names start with `Test` are exempt, but `TestMain` is not |

### Modernizers (golang.org/x/tools, report-only)

21 analyzers imported from the upstream `modernize` suite,
the same set `go fix` runs. Importing them means the shared
rules track each Go release without cairnlint maintaining a
copy. The summaries below are upstream's.

| Analyzer | Upstream summary |
| ---- | ---- |
| `any` | replace `interface{}` with `any` |
| `atomictypes` | replace basic types in `sync/atomic` calls with atomic types |
| `embedlit` | simplify references to embedded fields in composite literals |
| `forvar` | remove redundant re-declaration of loop variables |
| `importcomment` | remove obsolete comments specifying canonical import path |
| `mapsloop` | replace explicit loops over maps with calls to `maps` package |
| `minmax` | replace if/else statements with calls to `min` or `max` |
| `plusbuild` | remove obsolete `//+build` comments |
| `rangeint` | replace 3-clause for loops with for-range over integers |
| `reflecttypeassert` | replace `v.Interface().(T)` with `reflect.TypeAssert[T](v)` |
| `reflecttypefor` | replace `reflect.TypeOf(x)` with `TypeFor[T]()` |
| `slicesbackward` | replace backward loops over slices with `slices.Backward` |
| `slicesclip` | replace three-index slice expressions with `slices.Clip` |
| `slicescontains` | replace loops with `slices.Contains` or `slices.ContainsFunc` |
| `slicessort` | replace `sort.Slice` with `slices.Sort` for basic types |
| `stditerators` | use iterators instead of Len/At-style APIs |
| `stringscut` | replace `strings.Index` etc. with `strings.Cut` |
| `stringscutprefix` | replace `HasPrefix`/`TrimPrefix` with `CutPrefix` |
| `stringsseq` | replace ranging over `Split`/`Fields` with `SplitSeq`/`FieldsSeq` |
| `unsafefuncs` | replace unsafe pointer arithmetic with function calls |
| `waitgroupgo` | replace `wg.Add(1)`/`go`/`wg.Done()` with `wg.Go` |

Suppress them the same way as any other analyzer, by name:
`//nolint:rangeint`.

Four upstream analyzers are deliberately left out. Three
would report the same line as a cairnlint rule that
already covers the same ground:

| Skipped | Covered by |
| ---- | ---- |
| `errorsastype` | `prefererrorsastype` (fires on every `errors.As`) |
| `stringsbuilder` | `stringconcatinloop` |
| `testingcontext` | `contextbackground` and siblings |

The fourth, `newexpr`, duplicates nothing. It declares
analysis facts, so it would run over every dependency
package, the standard library included, and not only the
packages being checked. `httpstatusliteral` already makes
each run load those packages from source; leaving `newexpr`
out keeps a second analyzer from walking all of them.

Two more are absent because upstream disabled them in its
own suite, and cairnlint keeps its own versions: `bloop`
(see `preferbloop`) and `fmtappendf` (see
`preferfmtappendf`).

## Adding a new analyzer

1. Create `analyzers/<name>.go` with a constructor
   function (not an exported var)
2. Create `analyzers/<name>_test.go` using
   `findAnalyzer` and `analysistest.Run`
3. Create `analyzers/testdata/src/<name>/` with fixture
   files containing `// want` comments
4. Register in `analyzers/analyzers.go` `All()`
5. Add a row to the README table named after its category
6. Run `go test ./analyzers/` and `go build .`

`analyzers/readme_test.go` fails when a README table and
the registered set disagree.
