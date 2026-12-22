.DEFAULT_GOAL := help
SHELL := /bin/bash

COMPOSE := docker compose
WEB := pnpm --dir web

# Load local overrides for commands started from here, when present.
-include .env
export

.PHONY: help setup up down reset-data ps logs psql dev dev-server dev-web \
	build build-server build-web test test-server test-web lint check clean

help: ## Show this help
	@awk 'BEGIN {FS = ":.*## "} /^[a-z-]+:.*## / {printf "  %-14s %s\n", $$1, $$2}' $(MAKEFILE_LIST)

setup: ## Install dependencies and git hooks
	cd server && go mod download
	$(WEB) install --frozen-lockfile
	pre-commit install

up: ## Start PostgreSQL and Keycloak and wait until healthy
	$(COMPOSE) up --detach --wait

down: ## Stop the containers and keep their data
	$(COMPOSE) down

reset-data: ## Delete ALL local database and Keycloak data (asks first)
	@read -r -p "Delete all local Imperyalismo data? [y/N] " answer; \
	if [ "$$answer" = "y" ]; then $(COMPOSE) down --volumes; else echo "Cancelled."; fi

ps: ## Show container status
	$(COMPOSE) ps

logs: ## Follow container logs
	$(COMPOSE) logs --follow --tail=100

psql: ## Open a SQL shell on the game database
	$(COMPOSE) exec postgres sh -c 'psql -U "$$POSTGRES_USER" -d "$$POSTGRES_DB"'

dev: up ## Run the game server and web client together
	@$(MAKE) -j2 dev-server dev-web

dev-server: ## Run the game server on the host
	cd server && go run ./cmd/gameserver

dev-web: ## Run the web client on the host
	$(WEB) run dev

build: build-server build-web ## Build everything

build-server: ## Build the game server into server/bin
	cd server && go build -o bin/gameserver ./cmd/gameserver

build-web: ## Type-check and build the web client into web/dist
	$(WEB) run build

test: test-server test-web ## Run all unit tests

test-server: ## Run Go tests with the race detector
	cd server && go test -race ./...

test-web: ## Run web client tests
	$(WEB) run test

lint: ## Format and lint every tracked file
	pre-commit run --all-files

check: lint test build ## Run everything CI must pass

clean: ## Remove build output
	rm -rf server/bin web/dist
