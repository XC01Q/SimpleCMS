.PHONY: dev build test test-race lint sec-check docker-up docker-down clean

BINARY=simplecms

dev:
	go run ./cmd/simplecms

build:
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o $(BINARY) ./cmd/simplecms

test:
	go test -v ./...

test-race:
	CGO_ENABLED=1 go test -race -cover ./...

lint:
	golangci-lint run

sec-check:
	go run golang.org/x/vuln/cmd/govulncheck@latest ./...
	go run github.com/securego/gosec/v2/cmd/gosec@latest ./...

docker-up:
	docker compose up --build -d

docker-down:
	docker compose down

clean:
	rm -f $(BINARY) $(BINARY).exe coverage.out
