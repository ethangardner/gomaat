BINARY     := gomaat
CMD        := ./cmd/gomaat/
BUILD_DIR  := ./bin

GO         := $(shell which go 2>/dev/null || echo /usr/local/go/bin/go)

# Pinned so local runs and CI (duplication.yml) report the same clones.
JSCPD      := npx --yes jscpd@5.3.2

# Pinned here rather than as a go.mod tool so its dependencies stay out of the module.
GREMLINS   := $(GO) run github.com/go-gremlins/gremlins/cmd/gremlins@v0.10.2

.PHONY: all build install fmt vet test bench lint dup mutate clean tidy check

all: fmt vet test build

## build: compile the binary to ./bin/gomaat
build:
	$(GO) build -o $(BUILD_DIR)/$(BINARY) $(CMD)

## install: install the binary to $GOPATH/bin
install:
	$(GO) install $(CMD)

## fmt: format all Go source files
fmt:
	$(GO) fmt ./...

## vet: run go vet on all packages
vet:
	$(GO) vet ./...

## test: run all tests with coverage
test:
	$(GO) test -cover ./...

## test-verbose: run all tests with verbose output and coverage
test-verbose:
	$(GO) test -v -cover ./...

## bench: run all benchmarks with allocation stats
bench:
	$(GO) test -run '^$$' -bench . -benchmem ./...

## watchtest: re-run tests on any .go file change (requires entr)
watchtest:
	find . -name '*.go' | entr -c $(GO) test ./...

## lint: run golangci-lint
lint:
	golangci-lint run

## dup: report duplicated Go code with jscpd (requires Node.js; config in .jscpd.json)
dup:
	$(JSCPD) $(JSCPD_FLAGS) .

## mutate: run mutation tests with gremlins (pass options with GREMLINS_FLAGS)
mutate:
	$(GREMLINS) unleash $(GREMLINS_FLAGS) .

## tidy: tidy and verify go.mod / go.sum
tidy:
	$(GO) mod tidy
	$(GO) mod verify

## check: fmt + vet + lint + test (CI-style, no build artifact)
check: fmt vet lint test

## clean: remove the build directory
clean:
	rm -rf $(BUILD_DIR)

## help: print this help message
help:
	@echo "Usage: make <target>"
	@echo ""
	@sed -n 's/^## //p' $(MAKEFILE_LIST) | column -t -s ':' | sed -e 's/^/  /'
