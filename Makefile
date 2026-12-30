VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo 0.1.0-dev)
COMMIT  ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo unknown)
DATE    ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)

LDFLAGS := -s -w \
	-X github.com/lvnnew/alerthush/internal/version.Version=$(VERSION) \
	-X github.com/lvnnew/alerthush/internal/version.Commit=$(COMMIT) \
	-X github.com/lvnnew/alerthush/internal/version.Date=$(DATE)

.PHONY: build test e2e lint vet fmt demo report clean

build:
	go build -ldflags "$(LDFLAGS)" -o bin/alerthush ./cmd/alerthush

test:
	go test ./...

e2e:
	go test -tags e2e -count=1 ./test/e2e/ -timeout 5m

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

clean:
	rm -rf bin/ dist/
	rm -f report.html alerthush-snapshot.json
