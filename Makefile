.PHONY: check fmt vet lint vuln test build docker shellcheck

GOLANGCI_LINT ?= golangci-lint
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)

check: fmt vet lint vuln test

fmt:
	@test -z "$$(gofmt -l .)" || (gofmt -l . && exit 1)

vet:
	go vet ./...

lint:
	$(GOLANGCI_LINT) run ./...

vuln:
	govulncheck ./...

test:
	go test -race ./...

build:
	CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=$(VERSION)" -o gozar ./cmd/gozar

docker:
	docker build --build-arg VERSION=$(VERSION) -t gozar:dev .

shellcheck:
	docker run --rm -v "$(CURDIR):/mnt:ro" koalaman/shellcheck:stable install.sh scripts/*.sh
