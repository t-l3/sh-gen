# AGENTS.md — Developer & AI Agent Guide for `sh-gen`

This document describes the architecture, invariants, runtime/script ABI contract, and workflows for working on `sh-gen`.

---

## 1. Project Overview

`sh-gen` is a zero-dependency Go CLI that scans source files, shell scripts, or plain text files for `@shgen` annotations and generates Bash completion scripts backed by a shared Bash runtime engine.

Core design principles:
- **Zero external Go dependencies** (standard library only; see `go.mod`).
- **Declarative per-CLI completion scripts + shared Bash runtime engine**: each generated script defines a small `_<prog>_node()` metadata table, any `@shgen validation` / `@shgen external` snippets, and delegates all completion logic to `_shgen_complete`.
- **Non-invasive shell integration**: safe under `set -u` (`nounset`), preserves `$?`, never touches `PS0`, restores `PROMPT_COMMAND` and `DEBUG` traps cleanly, and never runs `eval` on untrusted command-line tokens.
- **Backwards-compatible runtime upgrades**: older generated scripts must continue to work unmodified when the shared runtime (`sh-gen.runtime.sh` or a newer embedded script) upgrades in place.

---

## 2. Repository Layout

| Path | Purpose |
|---|---|
| `main.go` | CLI entry point, flag parsing, directory/file scanning, TTY stdout guard, `--install` layout, and top-level legend execution via Bash (with pure-Go fallback). Also contains `sh-gen`'s own `@shgen` annotations at the top of the file. |
| `main_test.go` | CLI, scanning, `--install`, TTY detection, hostile `.bashrc`, and pure-Go fallback legend tests. |
| `internal/annotation/annotation.go` | Line-by-line `@shgen` scanner/parser supporting comment-prefix stripping, trailing-`\` continuations, and all annotation kinds (`module`, `command`, `argument`, `wildcard`, `validation`, `external`). |
| `internal/annotation/annotation_test.go` | Unit tests for annotation parsing and edge cases. |
| `internal/generator/generator.go` | Stages parsed annotations into a command/module tree (`stage`), computes `MaxOptWidth`, stamps `RuntimeVersion()` and `SpecVersion`, renders `template.bash`, and provides the pure-Go fallback `renderTopLevelLegend`. |
| `internal/generator/template.bash` | `text/template` for per-CLI completion scripts (`embed`, `source`, or `omit` runtime modes). |
| `internal/generator/runtime.bash` | Embedded (`//go:embed`) shared Bash runtime engine (`_shgen_complete`, interactive legend rendering/clearing, quoting, wildcard/masquerade delegation, record unpackers). |
| `internal/generator/generator_test.go` | Tests for generation, runtime versioning, ABI compatibility, interactive legend flush/clear hooks, wildcard/masquerade formatting, and end-to-end `.dev/` examples. |
| `internal/generator/completion_test.go` | Tests for completion resolution order, repeatable positionals, `file`/`nospace` options, quoting/escaping, and context variables. |
| `internal/generator/cd_search_test.go` | End-to-end tests for `.dev/cd-search.sh`. |
| `.dev/` | Real-world annotated examples (`k`, `cd-search.sh`, `example.txt`, `regen-all.sh`) used for manual and automated testing. |
| `Dockerfile` & `.github/workflows/docker.yml` | Multi-arch scratch container build and cross-compiled binary GitHub Releases (`linux/amd64`, `linux/arm64`, `linux/386`, `darwin/amd64`, `darwin/arm64`) injecting `internal/generator.Version` via `-ldflags`. |

---

## 3. End-to-End Pipeline

1. **Scan (`main.go` → `internal/annotation`)**:
   - `scanInputs` walks files/directories, skipping hidden directories, `node_modules`, `vendor`, and NUL-byte binary files.
   - `annotation.Scan` extracts `@shgen` directives (unrecognised/invalid lines are silently ignored so `@shgen` can appear freely in comments or docs).
2. **Stage (`internal/generator.stage`)**:
   - Pass 1 registers `module`, `validation`, and `external` annotations; wires nested module hierarchies iteratively (supporting child-before-parent order and `/`-qualified paths).
   - Pass 2 registers `command` nodes under resolved parent modules.
   - Pass 3 attaches `argument` (flag vs `position=N` positional) and `wildcard` specs.
   - Merges unscoped root + primary root module, sorts paths/validations deterministically, resolves `complete=` references, and computes `MaxOptWidth`.
3. **Render (`internal/generator/template.bash` + `runtime.bash`)**:
   - `RuntimeEmbed`: embeds the version-guarded runtime directly (used for `--output` and standalone stdout).
   - `RuntimeSource`: emits a lazy `source <RuntimePath>` check (used by `--install` for `[name].comp.sh`).
   - `RuntimeOmit`: omits the runtime when stdout is non-TTY and the parent shell already has a satisfying `_shgen_engine_version` loaded at `_shgen_engine_loaded == $$`.
4. **Legend Output (`main.go`)**:
   - When `bash` is available, executes the generated completion function with `_SHGEN_LEGEND_ONLY=1` (first trying with `~/.bashrc` so masqueraded CLIs like `kubectl` are discovered, then falling back to a clean shell).
   - When `bash` is unavailable (e.g. `scratch` container), uses `generator.Result.TopLevelLegend` rendered in pure Go.

---

## 4. Runtime ↔ Script ABI & Backwards-Compatibility Contract

**Critical Rule:** Users install per-CLI scripts (`[name].comp.sh`) that source a single shared `sh-gen.runtime.sh` (or source multiple standalone scripts into one shell). Upgrading `sh-gen` upgrades `sh-gen.runtime.sh` in place without regenerating existing `.comp.sh` files. **Therefore, a newer runtime MUST always execute older generated completion scripts without error or behavioural regression.**

### 4.1 Runtime Version Guard
- `runtime.bash` stamps `_shgen_runtime_ver='__SHGEN_RUNTIME_VERSION__'` (replaced by `generator.RuntimeVersion()`):
  - Release builds: semver injected via `-ldflags="-X github.com/t-l3/sh-gen/internal/generator.Version=vX.Y.Z"` (or Go module build info).
  - Local dev builds: `dev+<8-hex-sha256-of-runtime.bash>`.
- Reload rules (must remain identical between `runtime.bash` and `generator.IsVersionSatisfied`):
  - Empty loaded version → always upgrade.
  - Exact match → skip reload.
  - Either side `dev+*` (and not equal) → reload in place.
  - Both valid semver → reload only when `runtime > loaded` (never downgrade).
- Because new scripts always upgrade an older runtime in place, you do **not** need to support a brand-new script running on an older runtime—only **old scripts running on a newer runtime**.

### 4.2 `_shgen_complete` Call Signature & Spec Versioning
Generated completion wrappers call:
```bash
_shgen_complete --spec=2 '_<UPPER>' <use_groups> <max_opt_width> _<func>_node <known_paths...>
```
- `_shgen_complete` parses any leading `--*` options in a loop before reading the 4 fixed positional parameters (`var_prefix`, `use_groups`, `max_opt_width`, `node_fn`) followed by variadic `known_paths...`.
- **Legacy v1 scripts** (generated by `v0.1.x`) omit `--spec=N`; `_shgen_complete` defaults `spec_ver=1`.
- **Never** add a new fixed positional parameter before `known_paths...`—add a `--<name>=<value>` option before `$1` instead. Unknown `--*` flags are skipped cleanly.

### 4.3 Pipe-Delimited Record Formats
All packed arrays in `_<prog>_node()` follow two strict invariants:
1. **Extensible `opts` comes BEFORE `description`**, encoded as a comma-separated list of boolean flags (`repeat`, `nospace`, ...) and/or `key=value` tokens (`cond=_fn`, `cond=!_fn`, `group=ops`, `hint=FILE`, ...).
2. **`description` is ALWAYS the final field**, so free-form descriptions containing `|` (including trailing `|`) never split or corrupt parsing.

| Array | Spec v1 (legacy) | Spec v2 (current) | Decoder in `runtime.bash` |
|---|---|---|---|
| `sub_modules` | `name\|description` | `name\|opts\|description` | `_shgen_unpack_item` |
| `sub_commands` | `name\|description` | `name\|opts\|description` | `_shgen_unpack_item` |
| `flags` | `name\|alt\|complete\|opts\|description` | `name\|alt\|complete\|opts\|description` | `_shgen_unpack_record5` |
| `positionals` | `pos\|name\|complete\|opts\|description` | `pos\|name\|complete\|opts\|description` | `_shgen_unpack_record5` |

**Why parameter expansion instead of `IFS='|' read -r`:**
`_shgen_unpack_item` and `_shgen_unpack_record5` use pure Bash parameter expansion (`${_rest%%|*}` / `${_rest#*|}`) instead of `IFS='|' read -r ... <<< "$entry"`. In Bash, `read` strips a trailing delimiter character from the final variable (silently dropping a trailing `|` in descriptions) and incurs extra overhead. Always use these unpackers rather than `IFS='|' read`.

### 4.4 How to Safely Extend the Annotation Spec & Runtime

Follow this decision table whenever adding new features:

| Change | Safe Pattern | Bump `SpecVersion`? |
|---|---|---|
| New boolean option on `module`, `command`, `argument` (flag or positional) | Emit token in `opts` CSV (e.g. `hidden`, `deprecated`); read in `runtime.bash` via `_shgen_has_opt "$opts" <token>`. | **No** |
| New `key=value` option on `module`, `command`, `argument` | Emit `key=val` in `opts` CSV (ensure value contains neither `,` nor `\|`); read via `_shgen_get_opt "$opts" <key> <var>`. | **No** |
| New node-level or wildcard-level property (e.g. `node_opts`, `wc_opts`, `node_aliases`) | Declare `local <var>=""` (or `local -a <var>=()`) with a backwards-compatible default in `_shgen_complete` **before** calling `"$node_fn" "$context"`. Emit assignment in `template.bash` only when non-empty. | **No** |
| New script-level option passed to `_shgen_complete` | Add `--<flag>=<val>` handling to the leading `while [[ "${1:-}" == --* ]]` loop in `_shgen_complete` with a backwards-compatible default. | **No** |
| Structural change to pipe-delimited columns | Increment `generator.SpecVersion`, update `template.bash`/`generator.go` to emit `--spec=<N>`, branch on `$spec_ver` in the runtime unpacker while keeping **all** prior spec versions intact, and add a regression test with a verbatim legacy script. | **Yes** |

---

## 5. Key Runtime & Security Invariants

1. **No `eval` on user input**: `_shgen_dequote` parses quotes and backslash escapes purely in Bash so command substitutions like `"$(touch /tmp/pwned)` on the user's command line are never executed during completion.
2. **`set -u` (`nounset`) safety**: Every runtime function and hook must work cleanly when the user's shell has `set -u` enabled (always default optional globals via `${var:-}` / `${var:-0}`).
3. **Interactive TTY legend lifecycle**:
   - Enabled only when `[[ -n "$COMP_LINE" && -t 1 ]] && (( ! ${_SHGEN_LEGEND_ONLY:-0} ))`.
   - Suppresses below-prompt output when Readline is completing a single unique match (`${#COMPREPLY[@]} == 1`) and clears any stale legend inline.
   - Uses a temporary `DEBUG` trap (cleared on command execution) + self-reverting `PROMPT_COMMAND` hook (handles `unset`, empty string, string, and array `PROMPT_COMMAND`, preserves `$?`, restores any pre-existing `DEBUG` trap, and **never modifies `PS0`**).
   - Optional padding line below the prompt is off by default and toggled at runtime via `SHGEN_LEGEND_PADDING=1` (or `true`), applied only when the legend is not truncated and `total_rows < max_rows`.
4. **Conditional evaluation**: `_shgen_check_cond` evaluates `cond=<fn>` / `cond=!<fn>` tokens (on `sub_modules`, `sub_commands`, `flags`, `positionals`, `node_opts`, and `wc_opts`) in an isolated subshell with stdout/stderr suppressed (`( "$_shgen_c_fn" ) >/dev/null 2>&1`) and caches results per `_shgen_complete` invocation in a local associative array once context variables are finalized. Never run conditional checks via `eval` or directly in the user's shell (where `exit` or `cd` would terminate/corrupt the session).
5. **Shell variable completion**: `_shgen_parse_var_cur` and `_shgen_complete_var` detect unescaped expandable `$VAR` / `${VAR` / `${!VAR` / `${#VAR` suffixes (unquoted or inside double quotes, never inside single quotes or `$'...'`, without `eval`) for value-taking flags (space-separated and `=`), positional arguments, module/command `complete=`, and `wildcard`/`masquerade` completions. `compgen -v` runs in a subshell with internal `_shgen_*`, tracked `_shgen_ctx_vars`, and `_shgen_complete` locals unset (with `shopt -u localvar_unset` so shadowed user globals remain visible).
6. **Wildcard & masquerade formatting**:
   - `_shgen_parse_wildcard_item` recognises Cobra-style descriptions (`name  (desc)`) and tab-separated descriptions (`name\tdesc` or `name\t(desc)`), while avoiding false positives on filenames containing a single space before `(`.
   - `_shgen_print_wildcard` aligns wildcard entries with `sh-gen`'s `%${align_w}s\t(%s)` layout whenever descriptions are present or when filtering mixed local + wildcard results (falling back to `(${wc_masquerade})` when a masqueraded entry has no description), while keeping a compact multi-column grid on unfiltered plain wildcard lists.
   - Never mutate `COMPREPLY` entries during legend formatting—only format what is passed to `_shgen_emit`.
7. **Pure-Go legend parity**: When changing top-level legend layout in `runtime.bash`, keep `renderTopLevelLegend` in `internal/generator/generator.go` in sync (`TestRun_WithoutBash_FallsBackToPureGoLegend` verifies byte-for-byte parity between Bash and Go rendering).
8. **Keep `sh-gen`'s own annotations updated**: Whenever CLI flags in `main.go` change, update the `@shgen` annotations at the top of `main.go` and `README.md`.

---

## 6. Build, Test, and Development Workflows

### Run Tests
```bash
# Run full test suite (uncached; includes live bash completion & set -u tests)
go test -count=1 ./...

# Run a targeted test group
go test -count=1 -v ./internal/generator -run TestGenerate_RuntimeABI
```

### Build
```bash
# Local development build (stamps runtime version as dev+<hash>)
go build .

# Release-style build with explicit semantic version
go build -ldflags="-X github.com/t-l3/sh-gen/internal/generator.Version=v0.2.0" .
```

### Interactive Local Testing
From the repository root in an interactive Bash shell:
```bash
. .dev/regen-all.sh
```
This rebuilds `./sh-gen` and regenerates/installs/sources completions for `.dev/k`, `.dev/cd-search.sh`, and `sh-gen` (`main.go`) into `~/.config/t-l3/sh-gen/`.

### When Modifying `runtime.bash`
- `runtime.bash` is embedded at compile time (`//go:embed runtime.bash`), so its SHA-256 hash automatically updates `dev+<hash>` on rebuild, triggering in-place runtime reload when re-sourced.
- Test any new Bash helper with `bash --norc --noprofile -u -c ...` to verify `set -u` cleanliness.
- Verify both TTY interactive legend behaviour (`_shgen_flush_legend` / `_shgen_clear_legend_inline`) and non-TTY completion output (`runBashCompletion`).
