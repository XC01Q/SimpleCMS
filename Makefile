.PHONY: dev build quickstart test test-race vet lint sec-check shell-check i18n-check docs-check scripts-check tools ci docker-up docker-down clean

GOLANGCI_LINT_VERSION := v2.15.0
GOVULNCHECK_VERSION   := v1.10.0
GOSEC_VERSION         := v2.30.0
GITLEAKS_VERSION      := 8.30.1
SHELLCHECK_VERSION    := v0.12.0

ifeq ($(OS),Windows_NT)
	BINARY := simplecms.exe
else
	BINARY := simplecms
endif

dev:
	go run ./cmd/simplecms

build:
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o $(BINARY) ./cmd/simplecms

quickstart: build
	@bash -c 'set -euo pipefail; secret="$${SIMPLECMS_SECRET:-}"; if [ -z "$$secret" ]; then secret=$$(openssl rand -hex 24 2>/dev/null || printf "local-quickstart-dev-secret-change-me-123456"); fi; echo "SimpleCMS quickstart listening at http://127.0.0.1:8080 (open /setup)"; SIMPLECMS_SECRET="$$secret" SIMPLECMS_ADDR=127.0.0.1:8080 SIMPLECMS_BASE_URL=http://127.0.0.1:8080 SIMPLECMS_SECURE_COOKIES=false SIMPLECMS_CF_MODE=off SIMPLECMS_CF_ORIGIN_LOCK=false ./$(BINARY)'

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
	go run golang.org/x/vuln/cmd/govulncheck@$(GOVULNCHECK_VERSION) -show verbose ./...
	go run github.com/securego/gosec/v2/cmd/gosec@$(GOSEC_VERSION) ./...
	@bash -c 'if command -v gitleaks >/dev/null 2>&1; then gitleaks detect --source . --verbose --redact --config .gitleaks.toml; else echo "gitleaks not found locally (enforced in CI at v$(GITLEAKS_VERSION))"; fi'

shell-check:
	@bash -c 'set -euo pipefail; shopt -s nullglob; files=(install.sh scripts/*.sh); for f in "$${files[@]}"; do shebang=$$(head -n 1 "$$f"); case "$$shebang" in *bash*) bash -n "$$f"; if command -v shellcheck >/dev/null 2>&1; then shellcheck -s bash "$$f"; fi ;; *sh*) sh -n "$$f"; if command -v shellcheck >/dev/null 2>&1; then shellcheck -s sh "$$f"; fi ;; *) echo "Missing shebang in $$f" >&2; exit 1 ;; esac; done'

i18n-check:
	@bash ./scripts/check-i18n.sh

docs-check:
	@bash ./scripts/check-docs.sh

scripts-check: shell-check i18n-check docs-check

ci: vet lint sec-check test-race scripts-check build

docker-up:
	docker compose up --build -d

docker-down:
	docker compose down

clean:
	rm -f simplecms simplecms.exe coverage.out gosec.sarif
