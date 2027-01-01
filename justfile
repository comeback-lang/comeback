# comeback task runner. Requires `just`; this project never uses make.

ver := "0.1.0"
pkg := "github.com/comeback-lang/comeback"
bin := "_OUT/cb"
ldflags := "-X " + pkg + "/internal/version.Version=" + ver

# cb and the tests are programs of Go that run for a short time and leave much garbage. Go
# lets four times as much of it gather as it would, up to the limit, from where on it
# collects as often as it has to: the unit tests and the golden suite take a third less time
# that way. A value from outside is kept.
export GOGC := env("GOGC", "400")
export GOMEMLIMIT := env("GOMEMLIMIT", "2GiB")

# The tree-sitter command line tool that the grammar in editors/tree-sitter is built and
# tested with, pinned to a release and to the SHA-256 of its Linux x86-64 download.
tree_sitter_version := "0.27.2"
tree_sitter_sha256 := "7ed56d152c52437397b9fcaa43cf341f49933cecc1ca291843f0d347c6e2cb3a"
tree_sitter := justfile_directory() / "_OUT/tools/tree-sitter-" + tree_sitter_version
# The grammar with the parser tree-sitter generates from it, laid out as the repository
# comeback-lang/tree-sitter-comeback, and the parser built for the tests. The generated
# parser is C and is never committed here.
tree_sitter_dir := justfile_directory() / "_OUT/tree-sitter-comeback"
tree_sitter_parser := justfile_directory() / "_OUT/tree-sitter/comeback.so"
# The Neovim that the setup in editors/README.md is tested in, pinned in the same way.
neovim_version := "0.13.0"
neovim_sha256 := "c5729f72f4e1928b5a986237f6b9e0751471724734389c3d6110dab857a805a0"
neovim_dir := justfile_directory() / "_OUT/tools/neovim-" + neovim_version
# The plugin with which Neovim debugs, by the commit of its version 0.10.0.
nvim_dap_commit := "6a5bba0ddea5d419a783e170c20988046376090d"
nvim_dap_dir := justfile_directory() / "_OUT/tools/nvim-dap-" + nvim_dap_commit
# The Zed extension as its repository comeback-lang/zed-comeback holds it.
zed_dir := justfile_directory() / "_OUT/zed-comeback"
# The VS Code extension as it is packaged: editors/vscode with the TextMate grammar, the
# license and the packages that it needs when it runs.
vscode_dir := justfile_directory() / "_OUT/vscode-comeback"

# List available recipes.
default:
    @just --list

# Debug build of cb for the current platform.
build:
    go build -ldflags "{{ldflags}}" -o {{bin}} ./cmd/cb

# Measure the programs in bench/ and compare them with the numbers that are kept there: what they need in
# instructions, memory and size. It fails where one got worse, and takes about a minute.
bench *programs: build
    go run ./tools/bench {{programs}}

# Measure them and write the numbers of this system and architecture to bench/numbers.json.
bench-update *programs: build
    go run ./tools/bench -update {{programs}}

# Measure them beside the same programs in Go.
bench-go *programs: build
    go run ./tools/bench -go {{programs}}

# Rewrite the tables of Unicode normalization (internal/nfc/tables.go) from a copy of the
# Unicode Character Database, by default the one of Arch's unicode-character-database.
ucd dir="/usr/share/unicode":
    go run ./tools/ucdgen -ucd "{{dir}}" -o internal/nfc/tables.go

# The recipes that run tests state their limit: the suites run every case and grow with
# the language, and on a machine with few cores they take longer than the ten minutes
# that go test gives a package by default.
# Unit tests: the compiler, the Convertible Go analyzer and the golden harness itself.
test:
    go test ./... -timeout 30m

# Memory safety is proven twice, by two passes that know nothing of each other. This asks each of
# them alone: about every function of the must-fail cases, and about two thousand random functions
# whose loops lead borrows and views elsewhere, put calls off and return. A pass that has gone
# silent fails here, though the other one still refuses the program. With seeds, `just nets
# 5000-9000`, it judges the random functions of these alone.
nets seeds="1":
    CB_NETS="{{seeds}}" go test ./internal/build -run '^(TestTurns|TestEachNetAlone|TestRandomLoops)$' -count=1 -timeout 60m -v

# Write down what each pass says alone now. Review the diff afterwards.
nets-update:
    CB_NETS=1 go test ./internal/build -run '^(TestTurns|TestEachNetAlone|TestRandomLoops)$' -count=1 -timeout 60m -args -update

# Golden, must-fail and MIR suites, run through the freshly built cb. After the cases,
# every fix the compiler offers in a must-fail case is applied and the result compiled,
# every program that the README and doc/ show is run, and the exit program of the closed
# enums is given one more member. Then clang is asked for the widths of the types of
# package `c` on every target. The debug line information of every run case is read back.
# Last, programs that use up their stack are run, and their reports are compared.
#
# The cases run side by side, as many at a time as the machine has processors. A suite
# that is still too long for one job is run in parts, by jobs side by side: `just golden
# 2/3` runs the second part of three, and the parts of one count run every case exactly
# once between them. sanitize, panics and wasi take a part in the same way.
golden shard="": build
    CB_SHARD="{{shard}}" CB_GOLDEN=1 CB_BIN="{{justfile_directory()}}/{{bin}}" go test ./tests -run '^(TestGolden|TestCheck|TestWarnings|TestHints|TestFixes|TestFixCommand|TestConversations|TestServerSaysWhatCheckSays|TestServerIsAskedEverything|TestServerProcess|TestDocs|TestTwoNamesForAMap|TestLargeFrameIsReported|TestCTypesAgreeWithClang|TestAddingAMemberBreaksEverySwitch|TestRuntimeTexts|TestRuntimeReadsTables|TestLines|TestLibraries|TestNeverReturnsForALibrary|TestCFiles|TestCalledFunctions|TestSymbolizer|TestFamilyOfTypes|TestArenaAtItsEnds|TestLogAtItsEnds|TestStackOverflowIsReported|TestReportNamesTheValues|TestNoteOfARecursion|TestARecursionThatOnlyAddsIsALoop|TestProposedStackIsEnough|TestMergedFramesAreAskedFor|TestLargeFramesInARow|TestHandlerOfCIsKept|TestFaultBelowTheStackIsReported|TestRoomForStacks|TestCThatUsesUpTheStack|TestGuardsOfC|TestGuardsWhereThereIsC)$' -count=1 -timeout 30m -v

# Rewrite the golden expectation files from what cb produces now. Review the diff afterwards.
golden-update: build
    CB_SHARD="" CB_GOLDEN=1 CB_BIN="{{justfile_directory()}}/{{bin}}" go test ./tests -run '^(TestGolden|TestWarnings|TestHints|TestConversations)$' -count=1 -timeout 30m -v -args -update

# `cb debug` as an editor and as a person at a terminal uses it: the sessions in tests/debug, with the
# values, the goroutines and the stops that LLDB shows of a program. Needs LLDB; skipped with a
# message where it is missing (CB_DEBUGGER=required fails then).
# Play the debugger's sessions.
debugger: build
    CB_DEBUGGER="${CB_DEBUGGER:-1}" CB_BIN="{{justfile_directory()}}/{{bin}}" go test ./tests -run '^TestDebugger' -count=1 -timeout 30m -v

# Write down what the debugger says in its sessions now. Review the diff afterwards.
debugger-update: build
    CB_DEBUGGER=required CB_BIN="{{justfile_directory()}}/{{bin}}" go test ./tests -run '^TestDebugger$' -count=1 -timeout 30m -v -args -update

# Go as the oracle: every run case that is also a Go program must print the same in Go.
compat:
    CB_COMPAT=1 go test ./tests -run '^TestCompat$' -count=1 -v

# The run suite built with AddressSanitizer and its leak checker, which find memory
# errors in the support routines and in generated code, and memory that is never freed.
# Needs the sanitizer runtime of clang.
sanitize shard="": build
    CB_SHARD="{{shard}}" CB_SANITIZE=1 CB_GOLDEN=1 CB_BIN="{{justfile_directory()}}/{{bin}}" go test ./tests -run '^(TestSanitize|TestRuntimeReadsTables)$' -count=1 -timeout 30m -v

# Every run case built as a static program, which on Linux holds musl as its C library, and what cb
# says about a library that cannot be put into one. Needs musl; skipped with a message where it is
# missing (CB_STATIC=required fails then).
static shard="": build
    CB_SHARD="{{shard}}" CB_STATIC="${CB_STATIC:-1}" CB_BIN="{{justfile_directory()}}/{{bin}}" go test ./tests -run '^(TestStatic|TestStaticCFiles|TestStaticPrograms)$' -count=1 -timeout 30m -v

# A program that uses SQLite through its header: with the library of the system, and as a static program
# that holds SQLite, built from its own source. The folder is that of SQLite's amalgamation, with sqlite3.c and
# sqlite3.h in it. What a machine lacks is skipped with a message (CB_SQLITE=required fails then).
sqlite source="": build
    CB_SQLITE="${CB_SQLITE:-1}" CB_SQLITE_SOURCE="{{source}}" CB_BIN="{{justfile_directory()}}/{{bin}}" go test ./tests -run '^TestSQLite$' -count=1 -timeout 30m -v

# Every run case built so that its checks fail in turn, and run once for each: what a
# panic leaves behind on every way through a program, under AddressSanitizer and its leak
# checker, without and with -O. Needs the sanitizer runtime of clang.
panics shard="": build
    CB_SHARD="{{shard}}" CB_PANICS=1 CB_BIN="{{justfile_directory()}}/{{bin}}" go test ./tests -run '^TestPanicsInTurn$' -count=1 -timeout 30m -v

# The programs with goroutines on several threads, and in orders that a seed decides: built
# plainly, with AddressSanitizer, and with ThreadSanitizer, which watches the program in one
# build and its runtime as well in another. Needs both sanitizer runtimes of clang.
race shard="": build
    CB_SHARD="{{shard}}" CB_RACE=1 CB_BIN="{{justfile_directory()}}/{{bin}}" go test ./tests -run '^(TestThreads|TestEndsOfThreads|TestStacksOfThreads|TestTurnsOfThreads|TestWritersGetTheirTurn|TestSeedsDecide|TestGoneFramesAreFound|TestWhoAnswersIsNotReplaced|TestUnusedStacks|TestRacesAreFound|TestNumberOfThreads|TestPinnedGoroutines|TestThreadsOfPinnedGoroutines|TestThreadsWithC|TestThreadsAskedForMakeNoTurnShorter|TestThreadsThatRestEnd|TestCalledFunctions|TestHandlersAtEachInstruction)$' -count=1 -timeout 30m -v

# The same programs without the sanitizers, again and again for a number of seconds, on 1 to 16
# threads and with a new seed each time; then the whole walk of the model in which goroutines wait.
stress seconds="60": build
    CB_RACE=1 CB_STRESS="{{seconds}}" CB_BIN="{{justfile_directory()}}/{{bin}}" go test ./tests -run '^(TestThreads|TestEndsOfThreads|TestTheProgramEndsWhereAllWait|TestOneMoreStandsInWhereOneIsHeldUp|TestAPinnedGoroutineHasItsThread|TestAnotherOneGoesOnWhileCWaits|TestTheModelWithDrawnPrograms)$' -count=1 -timeout 60m -v

# Every run case built for wasm32-wasip1 and run under Node's WASI, without and with -O,
# against the expected files of the native run; then the limits of the target and the
# layout of its module. Needs wasi-libc, lld and clang's compiler runtime for wasm32,
# and Node; skipped with a message where they are missing (CB_WASI=required fails then).
wasi shard="": build
    CB_SHARD="{{shard}}" CB_WASI="${CB_WASI:-1}" CB_BIN="{{justfile_directory()}}/{{bin}}" go test ./tests -run '^(TestWasi|TestWasiCFiles|TestWasiLimits|TestWasiModule|TestWasiExternMismatch)$' -count=1 -timeout 30m -v

# The model of the ownership rules in Lean, under proof/: builds it, which checks every
# proof, then fails on any axiom beyond Lean's own three, which a sorry, an axiom the
# model declares and native_decide all are. Needs elan, which fetches the toolchain that
# proof/lean-toolchain names; skipped with a message where lake is missing
# (CB_PROOF=required fails then). Nothing else in this file needs Lean.
proof:
    #!/usr/bin/env bash
    set -euo pipefail
    PATH="$PATH:$HOME/.elan/bin"
    if ! command -v lake >/dev/null 2>&1; then
        if [ "${CB_PROOF:-}" = "required" ]; then
            echo "error: lake is missing, and CB_PROOF=required asks for the proofs"
            exit 1
        fi
        echo "skipped: lake is missing; install elan to check the proofs"
        exit 0
    fi
    cd proof
    lake build
    lake env lean Axioms.lean

# The model of the ownership rules as an oracle for the compiler: builds the command
# cbmodel under proof/ and runs the tests of tests/proof_test.go and
# tests/proof_mutants_test.go. The model reads the JSON of every program of the corpus and
# writes it back unchanged; cb and the model's checker judge each function the model
# covers, and must agree; then the mutator changes the programs of the corpus one thing at
# a time, and the two judge every mutant that passes the type checker. `n=COUNT` sets how
# many mutants are judged (2000 when not given, as in CI), `seed=SEED` the seed they are
# drawn with (1 when not given): `just proof-oracle n=20000`. Skipped with a message where
# lake is missing (CB_PROOF=required fails then).
proof-oracle *args:
    #!/usr/bin/env bash
    set -euo pipefail
    n=2000
    seed=1
    for a in {{args}}; do
        case "$a" in
            n=*) n="${a#n=}" ;;
            seed=*) seed="${a#seed=}" ;;
            *) echo "error: proof-oracle takes n=COUNT and seed=SEED, not $a"; exit 1 ;;
        esac
    done
    PATH="$PATH:$HOME/.elan/bin"
    if ! command -v lake >/dev/null 2>&1; then
        if [ "${CB_PROOF:-}" = "required" ]; then
            echo "error: lake is missing, and CB_PROOF=required asks for the oracle"
            exit 1
        fi
        echo "skipped: lake is missing; install elan to run the oracle"
        exit 0
    fi
    (cd proof && lake build cbmodel)
    CB_PROOF="${CB_PROOF:-1}" CB_PROOF_MUTANTS="$n" CB_PROOF_SEED="$seed" CB_MODEL="{{justfile_directory()}}/proof/.lake/build/bin/cbmodel" go test ./tests -run '^TestProof' -count=1 -v -timeout 0

# Linux x86-64 only, as the CI job of the editors; the download is checked against its
# pinned hash.
# Download the pinned tree-sitter command line tool into _OUT/tools, unless it is there.
tree-sitter-cli:
    #!/usr/bin/env bash
    set -euo pipefail
    if [ -x "{{tree_sitter}}" ]; then exit 0; fi
    mkdir -p "$(dirname "{{tree_sitter}}")"
    part="{{tree_sitter}}.gz.part"
    curl -fsSL -o "$part" "https://github.com/tree-sitter/tree-sitter/releases/download/v{{tree_sitter_version}}/tree-sitter-linux-x64.gz"
    if ! echo "{{tree_sitter_sha256}}  $part" | sha256sum -c --quiet -; then
        echo "the download of tree-sitter {{tree_sitter_version}} does not have the pinned hash; it was not kept"
        rm -f "$part"
        exit 1
    fi
    gunzip -c "$part" > "{{tree_sitter}}.part"
    rm -f "$part"
    chmod +x "{{tree_sitter}}.part"
    mv "{{tree_sitter}}.part" "{{tree_sitter}}"
    "{{tree_sitter}}" --version

# Linux x86-64 only too, and checked in the same way.
# Download the pinned Neovim into _OUT/tools, unless it is there.
neovim:
    #!/usr/bin/env bash
    set -euo pipefail
    if [ -x "{{neovim_dir}}/bin/nvim" ]; then exit 0; fi
    mkdir -p "$(dirname "{{neovim_dir}}")"
    part="$(mktemp -d "{{neovim_dir}}.part.XXXXXX")"
    trap 'rm -rf "$part"' EXIT
    curl -fsSL -o "$part/nvim.tar.gz" "https://github.com/neovim/neovim/releases/download/v{{neovim_version}}/nvim-linux-x86_64.tar.gz"
    if ! echo "{{neovim_sha256}}  $part/nvim.tar.gz" | sha256sum -c --quiet -; then
        echo "the download of Neovim {{neovim_version}} does not have the pinned hash; it was not kept"
        exit 1
    fi
    tar -xzf "$part/nvim.tar.gz" -C "$part"
    mv "$part/nvim-linux-x86_64" "{{neovim_dir}}"
    "{{neovim_dir}}/bin/nvim" --version | head -n 1

# Git holds what it fetches against the name of the commit.
# Fetch the pinned debugger plugin of Neovim into _OUT/tools, unless it is there.
nvim-dap:
    #!/usr/bin/env bash
    set -euo pipefail
    if [ -f "{{nvim_dap_dir}}/lua/dap.lua" ]; then exit 0; fi
    git init -q "{{nvim_dap_dir}}"
    git -C "{{nvim_dap_dir}}" fetch -q --depth 1 https://github.com/mfussenegger/nvim-dap "{{nvim_dap_commit}}"
    git -C "{{nvim_dap_dir}}" checkout -q FETCH_HEAD

# The generated parser goes to _OUT/tree-sitter-comeback, the built one to
# _OUT/tree-sitter.
# Generate the tree-sitter parser from editors/tree-sitter and build it for the tests.
tree-sitter: tree-sitter-cli
    #!/usr/bin/env bash
    set -euo pipefail
    out="{{tree_sitter_dir}}"
    if [ -e "$out/.git" ]; then
        echo "$out is a git repository, and this recipe empties its folder first: leave tree_sitter_dir as it is, and copy the export into the repository"
        exit 1
    fi
    rm -rf "$out"
    mkdir -p "$out" "$(dirname "{{tree_sitter_parser}}")"
    cp -R editors/tree-sitter/. "$out"
    cd "$out"
    "{{tree_sitter}}" generate
    "{{tree_sitter}}" build -o "{{tree_sitter_parser}}" .

# The repository comeback-lang/tree-sitter-comeback holds the grammar, its queries and
# tests, its README, the parser tree-sitter generates from it, and the license;
# committing them there is a step of its own.
# Lay out the tree-sitter grammar for its own repository, in _OUT/tree-sitter-comeback.
tree-sitter-export: tree-sitter
    cp LICENSE "{{tree_sitter_dir}}/LICENSE"
    printf 'src/** linguist-generated\n' > "{{tree_sitter_dir}}/.gitattributes"

# The files of editors/zed with the license, and the highlights of the grammar: a name that no
# theme of Zed knows is replaced by one that the themes know. Committing them in the
# repository comeback-lang/zed-comeback is a step of its own, after the commit of the grammar
# that editors/zed/extension.toml names.
# Lay out the Zed extension for its own repository, in _OUT/zed-comeback.
zed-export:
    #!/usr/bin/env bash
    set -euo pipefail
    out="{{zed_dir}}"
    rm -rf "$out"
    mkdir -p "$out"
    cp -R editors/zed/. "$out/"
    cp LICENSE "$out/LICENSE"
    sed -e 's/@module$/@variable @namespace/' -e 's/@character$/@string/' \
        editors/tree-sitter/queries/highlights.scm > "$out/languages/comeback/highlights.scm"

# The tree-sitter grammar's own tests, the gates of both grammars over the compiler's
# cases, and the VS Code extension's unit tests and its end to end test in VS Code. Needs
# a C compiler, node, and the packages of editors/vscode (`npm ci --ignore-scripts`
# there); a tool that is missing fails the recipe.
# Run every test of the editor support: the grammars and the VS Code extension.
editors: build tree-sitter neovim nvim-dap zed-export vscode-stage
    #!/usr/bin/env bash
    set -euo pipefail
    if [ ! -d editors/vscode/node_modules/@vscode/test-electron ]; then
        echo "the development packages of editors/vscode are not installed: run 'npm ci --ignore-scripts' in editors/vscode"
        exit 1
    fi
    cb="{{justfile_directory()}}/{{bin}}"
    (cd "{{tree_sitter_dir}}" && "{{tree_sitter}}" test)
    CB_EDITORS=required CB_TREE_SITTER="{{tree_sitter}}" CB_TREE_SITTER_PARSER="{{tree_sitter_parser}}" CB_NEOVIM="{{neovim_dir}}/bin/nvim" CB_NVIM_DAP="{{nvim_dap_dir}}" CB_ZED="{{zed_dir}}" CB_BIN="$cb" \
        go test ./tests -run '^(TestTreeSitter|TestTreeSitterCorpusCoversGrammar|TestTextMate|TestNeovim|TestNeovimDebugs|TestZed)$' -count=1 -v
    (cd editors/vscode && CB_EDITORS=required CB_BIN="$cb" npm test)
    (cd editors/vscode && CB_BIN="$cb" node test/e2e/run.js "{{vscode_dir}}")

# Built from the layout of vscode-stage; publishing it is a step of its own. The extension
# has a version of its own, in editors/vscode/package.json: it changes at other times than cb.
# Package the VS Code extension as _OUT/comeback-<version>.vsix.
vsix: vscode-stage
    #!/usr/bin/env bash
    set -euo pipefail
    cd "{{vscode_dir}}"
    version="$(node -p 'require("./package.json").version')"
    "{{justfile_directory()}}/editors/vscode/node_modules/.bin/vsce" package --out "{{justfile_directory()}}/_OUT/comeback-$version.vsix"

# The files of editors/vscode, the TextMate grammar from editors/textmate, the license,
# and the packages that the extension needs when it runs, each with its license: what of
# them is for other uses (types, source maps, the browser) stays behind.
# Lay out the VS Code extension as it is packaged, in _OUT/vscode-comeback.
vscode-stage:
    #!/usr/bin/env bash
    set -euo pipefail
    out="{{vscode_dir}}"
    rm -rf "$out"
    mkdir -p "$out/syntaxes"
    (cd editors/vscode && cp -R package.json README.md language-configuration.json .vscodeignore src icons "$out/")
    cp editors/textmate/comeback.tmLanguage.json "$out/syntaxes/"
    cp LICENSE "$out/LICENSE"
    if [ ! -d editors/vscode/node_modules/vscode-languageclient ]; then
        echo "the packages of editors/vscode are not installed: run 'npm ci --ignore-scripts' in editors/vscode"
        exit 1
    fi
    cd editors/vscode
    root="$(pwd)"
    packages="$(npm ls --omit=dev --all --parseable | tail -n +2)"
    for package in $packages; do
        find "${package#"$root"/}" -name node_modules -prune -o -name browser -prune -o -type f \
            \( -name '*.js' -o -name package.json -o -iname 'licen*' -o -iname 'thirdparty*' \) -print
    done | while read -r file; do
        mkdir -p "$out/$(dirname "$file")"
        cp "$file" "$out/$file"
    done

# Static checks: go vet, then the Convertible Go analyzer over the Stage 0 source.
vet:
    go vet ./...
    go run ./tools/cbvet ./...

# Fail if any Go file is not gofmt clean.
fmt-check:
    #!/usr/bin/env bash
    set -euo pipefail
    unformatted=$(gofmt -l .)
    if [ -n "$unformatted" ]; then
        echo "not gofmt clean:"
        echo "$unformatted"
        exit 1
    fi

# Fail if a commit after base lacks a Signed-off-by line naming its author (see
# CONTRIBUTING.md). CI runs it on every pull request, with the base of the pull request.
signoff-check base="origin/main":
    #!/usr/bin/env bash
    set -euo pipefail
    missing=0
    for c in $(git rev-list --no-merges --reverse "{{base}}..HEAD"); do
        author="$(git show -s --format='%an <%ae>' "$c")"
        if ! git show -s --format='%(trailers:key=Signed-off-by,valueonly)' "$c" | grep -qxF "$author"; then
            echo "error: commit $(git show -s --format='%h "%s"' "$c") is not signed off by its author"
            echo "  expected the line: Signed-off-by: $author"
            missing=1
        fi
    done
    if [ "$missing" -ne 0 ]; then
        echo
        echo "Every commit certifies the Developer Certificate of Origin with a sign off that"
        echo "names its author, as CONTRIBUTING.md explains. To add it to every commit of the"
        echo "branch, run these two commands:"
        echo
        echo "  git rebase --signoff {{base}}"
        echo "  git push --force-with-lease"
        exit 1
    fi
    echo "every commit after {{base}} is signed off by its author"

# Everything CI runs, in the order CI runs it.
check: fmt-check vet test nets golden

# Release build for Linux on x86-64.
release-linux-amd64:
    CGO_ENABLED=0 GOOS=linux GOARCH=amd64 GOAMD64=v1 go build -trimpath -ldflags "-s -w {{ldflags}}" -o _OUT/linux_amd64/cb ./cmd/cb

# Release build for Linux on arm64.
release-linux-arm64:
    CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -ldflags "-s -w {{ldflags}}" -o _OUT/linux_arm64/cb ./cmd/cb

# Release build for macOS on arm64.
release-darwin-arm64:
    CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build -trimpath -ldflags "-s -w {{ldflags}}" -o _OUT/darwin_arm64/cb ./cmd/cb

# Release builds for every tier 1 target.
release: release-linux-amd64 release-linux-arm64 release-darwin-arm64
    @echo "built cb {{ver}} for linux/amd64, linux/arm64 and darwin/arm64 under _OUT"

# Remove build output.
clean:
    rm -rf _OUT
