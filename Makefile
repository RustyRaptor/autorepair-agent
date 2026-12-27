# One command per check. `make check` runs everything CI runs.
# Tool versions are pinned in tools/go.mod and built into .tools/bin (`make tools`).
# This is the ETV Go standard (go-template) applied to a single-module project.

GO        ?= go
TOOLBIN   := $(CURDIR)/.tools/bin
GOLANGCI  := $(TOOLBIN)/golangci-lint
GOVULN    := $(TOOLBIN)/govulncheck
GOMUTEST  := $(TOOLBIN)/go-mutesting
MUTATE    ?= ./internal/core/...
COVERPKG  ?= ./...
COVER_MIN ?= 70
GO_IMAGE  ?= docker.io/library/golang:1.27.5
NAME      ?= autorepaird
MAIN      ?= ./cmd/$(NAME)
PKGS      := $(shell GOWORK=off $(GO) list ./...)
VERSION   ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
# Suppression comments (keep in sync with agent-guardrails), and the approval
# note one needs on its line: approved: <who> <YYYY-MM-DD> <why>.
APPROVED  := approved:[[:space:]]*[[:alnum:]_.@-]+[[:space:]]+[0-9]{4}-[0-9]{2}-[0-9]{2}[[:space:]]+[^[:space:]]
SUPPRESS  := //[[:space:]]*nolint\b|//[[:space:]]*lint:(file-)?ignore\b|(//|/\*)[[:space:]]*\#nosec\b

.PHONY: help tools fmt lint suppressions vuln test race cover mutate check build clean

help: ## List targets
	@grep -E '^[a-z]+:.*## ' $(MAKEFILE_LIST) | awk -F':.*## ' '{printf "  %-12s %s\n", $$1, $$2}'

tools: $(GOLANGCI) $(GOVULN) $(GOMUTEST) ## Build the pinned tools into .tools/bin

$(GOLANGCI): tools/go.mod tools/go.sum
	GOWORK=off $(GO) build -modfile=tools/go.mod -o $@ github.com/golangci/golangci-lint/v2/cmd/golangci-lint

$(GOVULN): tools/go.mod tools/go.sum
	GOWORK=off $(GO) build -modfile=tools/go.mod -o $@ golang.org/x/vuln/cmd/govulncheck

$(GOMUTEST): tools/go.mod tools/go.sum
	GOWORK=off $(GO) build -modfile=tools/go.mod -o $@ github.com/avito-tech/go-mutesting/cmd/go-mutesting

fmt: $(GOLANGCI) ## Format code (gofumpt + goimports)
	$(GOLANGCI) fmt

lint: suppressions $(GOLANGCI) ## golangci-lint (.golangci.yml); fails on any finding
	$(GOLANGCI) run ./...

suppressions: ## Fail on //nolint, //lint:ignore, #nosec without an `approved:` note
	@out="$$(grep -rnE --include='*.go' --exclude-dir=.tools '$(SUPPRESS)' . | grep -vE '$(APPROVED)' || true)"; \
	if [ -n "$$out" ]; then echo "unapproved suppressions (ask the user first):"; echo "$$out"; exit 1; fi

vuln: $(GOVULN) ## govulncheck (known vulnerabilities in code paths that ship)
	$(GOVULN) $(PKGS)

test: ## Unit tests, shuffled
	GOWORK=off $(GO) test -shuffle=on $(PKGS)

race: ## Shuffled tests with the race detector (in a Go container when cgo is unavailable)
	@if [ "$$($(GO) env CGO_ENABLED)" = "1" ] && command -v "$$($(GO) env CC)" >/dev/null 2>&1; then \
		echo "$(GO) test -race -shuffle=on $(PKGS)"; GOWORK=off $(GO) test -race -shuffle=on $(PKGS); \
	elif command -v podman >/dev/null 2>&1; then \
		echo "no cgo here: running go test -race in $(GO_IMAGE)"; \
		podman run --rm -v "$(CURDIR):/src:Z" -v go-mod-cache:/go/pkg/mod \
			-w /src -e GOTOOLCHAIN=local $(GO_IMAGE) go test -race -shuffle=on $(PKGS); \
	else \
		echo "race: needs cgo (a C compiler) or podman"; exit 1; \
	fi

cover: ## Coverage of the package, fails under COVER_MIN percent
	GOWORK=off $(GO) test -shuffle=on -coverpkg=$(COVERPKG) -coverprofile=coverage.out $(PKGS)
	@total="$$($(GO) tool cover -func=coverage.out | awk '/^total:/ {sub("%","",$$3); print $$3}')"; \
	echo "coverage: $$total% (minimum $(COVER_MIN)%)"; \
	awk -v t="$$total" -v m="$(COVER_MIN)" 'BEGIN { exit (t+0 >= m+0) ? 0 : 1 }' || { echo "coverage below $(COVER_MIN)%"; exit 1; }

mutate: $(GOMUTEST) ## Mutation tests of MUTATE (default all): survivor score. Slow, not in check
	$(GOMUTEST) $(MUTATE) | tail -20

check: lint vuln test race cover ## Everything CI runs

build: ## Static binary in bin/
	CGO_ENABLED=0 GOWORK=off $(GO) build -trimpath -ldflags "-X main.version=$(VERSION)" -o bin/$(NAME) $(MAIN)

clean: ## Remove build, coverage and tool output
	rm -rf report.json mutesting.log bin coverage.out .tools
