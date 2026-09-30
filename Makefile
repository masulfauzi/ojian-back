# Baca .env (bila ada) dan ekspor ke semua perintah.
ifneq (,$(wildcard ./.env))
include .env
export
endif

# CLI dicari di PATH, lalu di GOPATH/bin (lokasi `go install`). Bisa dioverride: make swag SWAG=/path/swag
GOBIN_DIR := $(shell go env GOPATH)/bin
SWAG ?= $(shell command -v swag 2>/dev/null || echo $(GOBIN_DIR)/swag)
MIGRATE ?= $(shell command -v migrate 2>/dev/null || echo $(GOBIN_DIR)/migrate)

# $(strip) membuang spasi sisa komentar inline di .env.
DB_URL ?= postgres://$(strip $(DB_USER)):$(strip $(DB_PASSWORD))@$(strip $(DB_HOST)):$(strip $(DB_PORT))/$(strip $(DB_NAME))?sslmode=$(strip $(DB_SSLMODE))

.PHONY: run build test lint swag db-up db-down migrate-up migrate-down migrate-create seed

run:
	go run ./cmd/api

build:
	go build -o ./bin/api ./cmd/api

test:
	go test ./... -race -cover

lint:
	go vet ./...

swag:
	$(SWAG) init -g cmd/api/main.go -o docs --parseInternal --parseDependency

db-up:
	docker compose up -d

db-down:
	docker compose down

migrate-up:
	$(MIGRATE) -path migrations -database "$(DB_URL)" up

migrate-down:
	$(MIGRATE) -path migrations -database "$(DB_URL)" down 1

migrate-create:
ifndef name
	$(error gunakan: make migrate-create name=create_xxx_table)
endif
	$(MIGRATE) create -ext sql -dir migrations -seq $(name)

seed:
	go run ./cmd/seed
