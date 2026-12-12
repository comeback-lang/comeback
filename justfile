# comeback task runner. Requires `just`; this project never uses make.

ver := "0.1.0"
pkg := "github.com/comeback-lang/comeback"
bin := "_OUT/cb"
ldflags := "-X " + pkg + "/internal/version.Version=" + ver

# List available recipes.
default:
    @just --list

# Debug build of cb for the current platform.
build:
    go build -ldflags "{{ldflags}}" -o {{bin}} ./cmd/cb

# Unit tests: the compiler, the Convertible Go analyzer and the golden harness itself.
test:
    go test ./...

# Golden, must-fail and MIR suites, run through the freshly built cb. After the cases,
# every fix the compiler offers in a must-fail case is applied and the result compiled,
# and what the README shows is run.
golden: build
    CB_GOLDEN=1 CB_BIN="{{justfile_directory()}}/{{bin}}" go test ./tests -run '^(TestGolden|TestFixes|TestReadme|TestTwoNamesForAMap|TestLargeFrameIsReported)$' -count=1 -v

# Rewrite the golden expectation files from what cb produces now. Review the diff afterwards.
golden-update: build
    CB_GOLDEN=1 CB_BIN="{{justfile_directory()}}/{{bin}}" go test ./tests -run '^TestGolden$' -count=1 -v -args -update

# Go as the oracle: every run case that is also a Go program must print the same in Go.
compat:
    CB_COMPAT=1 go test ./tests -run '^TestCompat$' -count=1 -v

# The run suite built with AddressSanitizer and its leak checker, which find memory
# errors in the support routines and in generated code, and memory that is never freed.
# Needs the sanitizer runtime of clang.
sanitize: build
    CB_SANITIZE=1 CB_GOLDEN=1 CB_BIN="{{justfile_directory()}}/{{bin}}" go test ./tests -run '^TestSanitize$' -count=1 -v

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

# Everything CI runs, in the order CI runs it.
check: fmt-check vet test golden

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
