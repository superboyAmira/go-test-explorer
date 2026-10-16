# go-test-explorer — local build/install targets.
#
# All targets build from the local checkout only: none of them contact the
# remote git repository. `install` puts the binary where `go env GOPATH`/bin
# (usually already on PATH) can reach it, so the tool is callable from any
# directory.
#
#   make install   # build and copy to $(GOBIN)/go-test-explorer (PATH)
#   make build     # build the binary into this directory
#   make test      # go vet + go test ./...  (the verify gate)
#   make clean     # remove the locally-built binary

GO      ?= go
BIN     := go-test-explorer
# Default install location: a directory already on the user's PATH so the
# binary is callable from anywhere without editing shell config. Override with
# `make install GOBIN=/elsewhere` when preferred.
GOBIN   ?= $(HOME)/.local/bin

.PHONY: all build install test vet gofmt clean

all: build

# Build the local binary into the project directory.
build:
	$(GO) build -o ./$(BIN) ./cmd/$(BIN)

# Build and place the binary on a PATH directory (no remote repo involved).
install:
	@mkdir -p $(GOBIN)
	$(GO) build -o $(GOBIN)/$(BIN) ./cmd/$(BIN)
	@echo "installed $(BIN) -> $(GOBIN)/$(BIN)"
	@if ! echo "$$PATH" | tr ':' '\n' | grep -qFx "$(GOBIN)"; then \
		echo "NOTE: $(GOBIN) is not on your PATH; add it to ~/.zshrc, e.g.:"; \
		printf '  export PATH="$$PATH:%s"\n' "$(GOBIN)"; \
	fi

# Verify gate: vet then run the full unit and integration test suite.
vet:
	$(GO) vet ./...

test:
	$(GO) test ./... -count=1

# Check gofmt formatting.
gofmt:
	@test -z "$$(gofmt -l .)" || { echo "gofmt needed on:"; gofmt -l .; exit 1; }

clean:
	rm -f ./$(BIN)