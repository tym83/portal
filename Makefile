export GOFLAGS := -p=2

VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X main.version=$(VERSION)

.PHONY: all build web go lint test chart clean

all: build

## build: the interface of both faces and the program that carries it
build: web go

## web: check and build the interface into web/dist
web:
	cd web && pnpm install --frozen-lockfile && pnpm build

## go: build the program (web/dist must be built)
go:
	CGO_ENABLED=0 nice go build -trimpath -ldflags "$(LDFLAGS)" -o portal ./cmd/portal

## lint: every static check
lint:
	nice golangci-lint run
	hack/check-borders.sh
	go run ./hack/check-names
	cd web && pnpm lint

## test: Go tests with the race detector and the interface's tests
test:
	nice go test -race ./...
	cd web && pnpm test

## chart: check the Helm chart
chart:
	hack/check-chart.sh

## clean: remove what the build made
clean:
	rm -rf portal web/dist/client web/dist/partner
