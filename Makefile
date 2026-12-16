VERSION ?= dev
LDFLAGS := -s -w -X main.version=$(VERSION)

.PHONY: build test vet fmt check

build:
	go build -trimpath -ldflags "$(LDFLAGS)" -o bin/agentready ./cmd/agentready

test:
	go test -race ./...

vet:
	go vet ./...

fmt:
	gofmt -l -w .

# check is what CI runs: formatting, vet and the race-enabled tests.
check:
	@test -z "$$(gofmt -l .)" || { echo "gofmt needed:"; gofmt -l .; exit 1; }
	go vet ./...
	go test -race ./...
