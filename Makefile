.PHONY: help build run migrate test test-integration vet fmt check tidy db-up db-down db-reset smoke docker-build clean

BINARY := bin/otpgate
VERSION ?= dev
TEST_DSN := postgres://postgres:postgres@localhost:5435/otpgate_test?sslmode=disable

help: ## Show available targets
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*?## "}; {printf "  \033[36m%-16s\033[0m %s\n", $$1, $$2}'

build: ## Compile the binary
	@mkdir -p bin
	go build -ldflags="-X main.version=$(VERSION)" -o $(BINARY) ./cmd/otpgate

run: ## Run the API with .env loaded
	@set -a; [ -f .env ] && . ./.env; set +a; go run ./cmd/otpgate serve

migrate: ## Apply migrations, then exit
	@set -a; [ -f .env ] && . ./.env; set +a; go run ./cmd/otpgate migrate

test: ## Unit tests (database tests skip)
	go test ./... -race -count=1

test-integration: db-up ## Unit + database tests
	@docker compose exec -T postgres psql -U postgres -tAc "SELECT 1 FROM pg_database WHERE datname='otpgate_test'" | grep -q 1 || \
		docker compose exec -T postgres psql -U postgres -q -c "CREATE DATABASE otpgate_test"
	TEST_DATABASE_URL=$(TEST_DSN) go test ./... -race -count=1

vet: ## go vet
	go vet ./...

fmt: ## gofmt
	gofmt -w .

tidy: ## go mod tidy
	go mod tidy

check: fmt vet test-integration ## Everything to run before a commit

smoke: ## Send + verify over HTTP against a running server with the console channel (see scripts/smoke.sh)
	./scripts/smoke.sh

db-up: ## Start Postgres on :5435
	docker compose up -d postgres
	@until docker compose exec -T postgres pg_isready -U postgres -d otpgate >/dev/null 2>&1; do sleep 1; done
	@echo "postgres ready on localhost:5435"

db-down: ## Stop Postgres
	docker compose down

db-reset: ## Drop and recreate the local database
	docker compose down -v
	$(MAKE) db-up

docker-build: ## Build the image
	docker build -t otpgate:$(VERSION) --build-arg VERSION=$(VERSION) .

clean: ## Remove build output
	rm -rf bin
