GO ?= go
GOFMT = $(shell $(GO) env GOROOT)/bin/gofmt
export GOTOOLCHAIN := local

.PHONY: check build run test test-race test-integration vet fmt fmt-check web-install web-check web-dev web-integration integration

check: fmt-check vet test-race build web-check

build:
	mkdir -p bin
	$(GO) build -o bin/neuron ./cmd/neuron

run:
	$(GO) run ./cmd/neuron serve

test:
	$(GO) test -count=1 ./...

test-race:
	$(GO) test -race -count=1 ./...

test-integration:
	$(GO) test -race -count=1 ./tests/integration

vet:
	$(GO) vet ./...

fmt:
	$(GO) fmt ./...

fmt-check:
	@files=$$("$(GOFMT)" -l cmd internal tests) || exit $$?; if [ -n "$$files" ]; then printf '%s\n' "$$files"; exit 1; fi

web-install:
	npm --prefix web ci

web-check:
	npm --prefix web test
	npm --prefix web run build

web-dev:
	npm --prefix web run dev

web-integration:
	GO="$(GO)" npm --prefix web run test:integration

integration: test-integration web-integration
