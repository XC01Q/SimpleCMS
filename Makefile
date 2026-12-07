.PHONY: dev build test test-race vet lint sec-check tools ci docker-up docker-down clean

GOLANGCI_LINT_VERSION := v2.15.0
GOVULNCHECK_VERSION   := v1.10.0
GOSEC_VERSION         := v2.30.0

ifeq ($(OS),Windows_NT)
	BINARY := simplecms.exe
else
	BINARY := simplecms
endif

dev:
	go run ./cmd/simplecms

build:
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o $(BINARY) ./cmd/simplecms

vet:
	go vet ./...

test:
	go test -count=1 -v ./...

test-race:
	CGO_ENABLED=1 go test -race -coverprofile=coverage.out ./...

tools:
	go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION)
	go install golang.org/x/vuln/cmd/govulncheck@$(GOVULNCHECK_VERSION)
	go install github.com/securego/gosec/v2/cmd/gosec@$(GOSEC_VERSION)

lint:
	go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION) config verify
	go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION) run ./...

sec-check:
	go run golang.org/x/vuln/cmd/govulncheck@$(GOVULNCHECK_VERSION) ./...
	go run github.com/securego/gosec/v2/cmd/gosec@$(GOSEC_VERSION) ./...

ci: vet lint sec-check test-race build

docker-up:
	docker compose up --build -d

docker-down:
	docker compose down

clean:
	rm -f simplecms simplecms.exe coverage.out gosec.sarif
