VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo 0.1.0-dev)
COMMIT  ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo unknown)
DATE    ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)

LDFLAGS := -s -w \
	-X github.com/lvnnew/alerthush/internal/version.Version=$(VERSION) \
	-X github.com/lvnnew/alerthush/internal/version.Commit=$(COMMIT) \
	-X github.com/lvnnew/alerthush/internal/version.Date=$(DATE)

.PHONY: build test e2e engine-test lint vet fmt demo report release-notes clean

build:
	go build -ldflags "$(LDFLAGS)" -o bin/alerthush ./cmd/alerthush

test:
	go test ./...

e2e:
	timeout 5m go test -tags e2e -count=1 ./test/e2e/ -timeout 5m

# Separate module under test/engine — does not bloat the main go.mod.
engine-test:
	timeout 10m $(MAKE) -C test/engine test

lint:
	golangci-lint run ./...

vet:
	go vet ./...

fmt:
	gofmt -w $$(go list -f '{{.Dir}}' ./...)

demo: build
	./bin/alerthush demo

report: build
	./bin/alerthush report --snapshot examples/demo.json -o report.html

release-notes:
	./scripts/release-notes.sh CHANGELOG.md

clean:
	rm -rf bin/ dist/
	rm -f report.html alerthush-snapshot.json
