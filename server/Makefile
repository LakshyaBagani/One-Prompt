# One-Prompt API (Go). Configuration comes from the environment or .env.

TEST_DATABASE_URL ?= postgresql://localhost:5432/postgres
IMAGE ?= oneprompt-api

.PHONY: run build migrate test test-unit vet docker tidy bench

run:            ## start the API (applies pending migrations first)
	go run ./cmd/api

build:          ## build ./bin/api
	go build -trimpath -o bin/api ./cmd/api

migrate:        ## apply pending migrations and exit
	go run ./cmd/api migrate

test:           ## all tests; database tests create and drop their own databases
	TEST_DATABASE_URL=$(TEST_DATABASE_URL) go test -race ./...

test-unit:      ## tests that need no database
	go test ./...

vet:
	go vet ./...

docker:         ## build the container image
	docker build -t $(IMAGE) .

tidy:
	go mod tidy

bench:          ## prompt/model benchmark with real model calls (costs money; never part of the tests)
	go run ./internal/ai/bench -stage all
