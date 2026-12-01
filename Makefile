.PHONY: run-api run-worker test build tidy

run-api:
	go run ./cmd/taipan --role=api

run-worker:
	go run ./cmd/taipan --role=worker

test:
	go test ./...

lint:
	gofmt -w $$(go list -f '{{join .GoFiles " "}}' ./... 2>$$(if exist NUL echo NUL))

build:
	go build -o bin/taipan ./cmd/taipan

tidy:
	go mod tidy

# ==================================
# Taipan development tools
# ==================================

dev-up:
	docker compose -f deploy/docker-compose.dev.yml up -d

dev-down:
	docker compose -f deploy/docker-compose.dev.yml down

dev-logs:
	docker compose -f deploy/docker-compose.dev.yml logs -f

dev-cli:
	go run -tags devtools ./cmd/taipan-dev

dev-seed:
	go run -tags devtools ./cmd/taipan-dev seed

dev-reset:
	go run -tags devtools ./cmd/taipan-dev reset

dev-pay:
	go run -tags devtools ./cmd/taipan-dev pay

dev-check:
	go run -tags devtools ./cmd/taipan-dev check

dev-test:
	go test -tags devtools ./...

dev-build:
	docker compose -f deploy/docker-compose.dev.yml build
