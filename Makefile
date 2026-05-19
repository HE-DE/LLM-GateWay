.PHONY: build test lint dev db-migrate db-migrate-down sqlc-gen docker-up docker-down

build:
	go build -o bin/gateway ./cmd/gateway
	go build -o bin/control ./cmd/control
	go build -o bin/worker ./cmd/worker

test:
	go test -race -count=1 ./...

test-integration:
	go test -tags=integration -count=1 ./...

lint:
	golangci-lint run ./...

dev:
	air -c .air.toml

db-migrate:
	migrate -path migrations -database "postgres://llm_gateway:dev-password@localhost:5432/llm_gateway?sslmode=disable" up

db-migrate-down:
	migrate -path migrations -database "postgres://llm_gateway:dev-password@localhost:5432/llm_gateway?sslmode=disable" down

sqlc-gen:
	sqlc generate

docker-up:
	docker compose up -d

docker-down:
	docker compose down
