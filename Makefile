GOCACHE ?= /tmp/contextq-go-cache
PREFIX ?= $(HOME)/.local
BINDIR ?= $(PREFIX)/bin

TRELLIS_SIDECARS := \
	internal/mcpserver/server.go.trellis \
	go.mod.trellis \
	Makefile.trellis \
	cmd/contextq/main.go.trellis \
	internal/cli/root.go.trellis \
	internal/cli/config.go.trellis \
	internal/cli/output.go.trellis \
	internal/cli/queue.go.trellis \
	internal/cli/item.go.trellis \
	internal/domain/domain.go.trellis \
	internal/store/store.go.trellis \
	internal/fsstore/item.go.trellis \
	internal/fsstore/journal.go.trellis \
	internal/fsstore/lock.go.trellis \
	internal/fsstore/persistence.go.trellis \
	internal/fsstore/projection.go.trellis \
	internal/fsstore/queue.go.trellis \
	internal/fsstore/sync_windows.go.trellis \
	internal/fsstore/sync_other.go.trellis \
	internal/fsstore/store.go.trellis

.PHONY: check build install test vet trellis-lint

check: test vet trellis-lint

build:
	mkdir -p bin
	GOCACHE=$(GOCACHE) go build -buildvcs=false -o bin/contextq ./cmd/contextq

install: build
	mkdir -p $(BINDIR)
	install -m 0755 bin/contextq $(BINDIR)/contextq

test:
	GOCACHE=$(GOCACHE) go test ./...

vet:
	GOCACHE=$(GOCACHE) go vet ./...

trellis-lint:
	trellis lint $(TRELLIS_SIDECARS)
