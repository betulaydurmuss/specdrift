BIN     := bin/specdrift
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X main.version=$(VERSION)
OLD     ?= internal/demo/specs/pantry-1.1.yaml
NEW     ?= internal/demo/specs/pantry-2.0.yaml

.PHONY: build test lint demo diff mock docker clean

build:
	go build -trimpath -ldflags "$(LDFLAGS)" -o $(BIN) ./cmd/specdrift

test:
	go test -race ./...

lint:
	golangci-lint run ./...

demo: build
	$(BIN) serve -demo

diff: build
	$(BIN) diff $(OLD) $(NEW)

mock: build
	$(BIN) mock $(NEW)

docker:
	docker build --build-arg VERSION=$(VERSION) -t specdrift:$(VERSION) .

clean:
	rm -rf bin dist
