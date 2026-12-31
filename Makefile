DB_URL ?= postgres://payhook:payhook@localhost:5432/payhook?sslmode=disable

.PHONY: db-up db-down test test-integration run up vet

db-up: ## start PostgreSQL in Docker
	docker compose up -d --wait db

db-down: ## stop PostgreSQL and delete its data
	docker compose down -v

vet:
	go vet ./...

test: ## unit tests only (no database needed)
	go test -race ./...

test-integration: ## all tests, including PostgreSQL ones (run db-up first)
	PAYHOOK_TEST_DATABASE_URL="$(DB_URL)" go test -race -count=1 ./...

run: ## run the service locally against the Docker database
	PAYHOOK_DATABASE_URL="$(DB_URL)" PAYHOOK_SECRETS=paybox=dev-secret go run ./cmd/payhook

up: ## run database and service in Docker
	docker compose up --build
