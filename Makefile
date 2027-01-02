.DEFAULT_GOAL := help
SHELL := /bin/bash

COMPOSE := docker compose
WEB := pnpm --dir web
BUF := web/node_modules/.bin/buf
# Scratch space for the proto checks, ignored by git.
PROTO_TMP := web/node_modules/.cache/proto
# The branch that proto-breaking compares with.
PROTO_BASE ?= origin/main

# Lowest accepted Go statement coverage, in percent.
COVER_MIN := 90

# Load local overrides for commands started from here, when present.
-include .env
export

.PHONY: help setup up down reset-data ps logs psql migrate migrate-down dev dev-server dev-web \
	build build-server build-web test test-server test-web cover cover-server cover-web lint check clean \
	generate proto-check proto-breaking map assets units

help: ## Show this help
	@awk 'BEGIN {FS = ":.*## "} /^[a-z0-9-]+:.*## / {printf "  %-14s %s\n", $$1, $$2}' $(MAKEFILE_LIST)

setup: ## Install dependencies and git hooks
	cd server && go mod download
	$(WEB) install --frozen-lockfile
	pre-commit install

REALM_FILE := deploy/keycloak/realm-imperyalismo.json
# Hands the files to Compose, see docker-compose.yaml.
WITH_FILES := INIT_KEYCLOAK_DB_SQL="$$(cat deploy/postgres/init-keycloak-db.sql)" KEYCLOAK_REALM_JSON="$$(cat $(REALM_FILE))"

# All worktrees share the containers. One that runs with the same configuration is left alone, even if the realm file
# here is another version. Then this says so.
up: ## Start PostgreSQL, the one for tests and Keycloak and wait until healthy
	$(WITH_FILES) $(COMPOSE) up --detach --wait
	@if [ "$$($(COMPOSE) exec -T keycloak cat /opt/keycloak/data/import/realm-imperyalismo.json)" != "$$(cat $(REALM_FILE))" ]; then \
		echo "Note: Keycloak runs with another version of $(REALM_FILE), perhaps from another worktree, and keeps it."; \
		echo "To use the version of this worktree, see 'The local login realm' in README.md."; \
	fi

.PHONY: keycloak
keycloak: ## Replace the Keycloak container of all worktrees by one with the realm file from here. See README.md
	$(WITH_FILES) $(COMPOSE) up --detach --wait --force-recreate --no-deps keycloak

# Renders the configuration as if it were in two directories, which need not exist. Any difference is a path, which would
# make worktrees replace each other's containers. Needs the docker command, but no running Docker.
.PHONY: compose-check
compose-check: ## Check that docker-compose.yaml means the same in every worktree
	@set -euo pipefail; \
	one="$$($(COMPOSE) --file docker-compose.yaml --project-directory /worktree-one config)"; \
	two="$$($(COMPOSE) --file docker-compose.yaml --project-directory /worktree-two config)"; \
	diff <(echo "$$one") <(echo "$$two") || \
		{ echo "docker-compose.yaml depends on its directory, so 'make up' would replace the containers of other worktrees." >&2; exit 1; }

# The tests that need a database call this, so that they do not skip where the containers are older than
# postgres-test. It never replaces a running container, which another worktree may be using. The second try is
# for two worktrees that create it at the same moment. Without Docker the tests skip, or fail in CI.
.PHONY: test-database
test-database:
	@$(COMPOSE) up --detach --wait --no-recreate postgres-test || $(COMPOSE) up --detach --wait --no-recreate postgres-test || \
		echo "The PostgreSQL for tests did not start. Tests that need it are skipped." >&2

# Starts a command with a guard, which removes its processes, containers, databases and temporary files when it ends, also after
# kill -9. The guard needs the PostgreSQL for tests, unless the command goes without databases. See tests/README.md.
TEST_RUN := $(CURDIR)/server/bin/testrun run

.PHONY: testrun test-leftovers
testrun:
	@cd server && go build -o bin/testrun ./cmd/testrun

# Lists both servers of docker-compose.yaml, or those in DATABASE_URL and TEST_DATABASE_URL.
test-leftovers: testrun ## List old test databases, directories and containers, also on the server with your own data. DROP=yes removes those that are left over
	@server/bin/testrun leftovers $(if $(filter yes,$(DROP)),-drop)

down: ## Stop the containers of all worktrees and keep their data, except that of tests
	$(COMPOSE) down

reset-data: ## Delete ALL local database and Keycloak data, of all worktrees (asks first)
	@read -r -p "Delete all local Imperyalismo data in the Compose project $${COMPOSE_PROJECT_NAME:-imperyalismo}, which ALL worktrees share? [y/N] " answer; \
	if [ "$$answer" = "y" ]; then $(COMPOSE) down --volumes; else echo "Cancelled."; fi

ps: ## Show container status
	$(COMPOSE) ps

logs: ## Follow container logs
	$(COMPOSE) logs --follow --tail=100

psql: ## Open a SQL shell on the game database
	$(COMPOSE) exec postgres sh -c 'psql -U "$$POSTGRES_USER" -d "$$POSTGRES_DB"'

migrate: ## Apply all pending database migrations
	cd server && go run ./cmd/migrate up

migrate-down: ## Roll back the newest database migration
	cd server && go run ./cmd/migrate down

.PHONY: identity
identity: ## Set up Google and Microsoft sign-in, and with MCP_URL agents, in Keycloak. See docs/runbooks/identity.md
	cd server && go run ./cmd/identity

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

# Go does not notice changes in content/, which is outside its module, so -count=1 turns off cached
# results. With the race detector the simulation tests can take longer than the 10 minutes that Go gives a
# package, where packages share few processors.
# Their databases are not those of the run: each test drops its own, and a later one those of killed tests.
GO_TEST_RUN := $(TEST_RUN) -without=databases,containers
RACE_TEST := $(GO_TEST_RUN) go test -count=1 -race -timeout 25m

# In parts one after the other, so that each has the time limit and the processors to itself.
test-server: test-server-state test-server-secrecy test-server-leaks test-server-sim test-server-other ## Run Go tests with the race detector

# The parts of test-server, which CI runs side by side. The tests of sim/state take the longest by far,
# much of that for the test that views give nothing away. CI runs that one in halves. Only cover-server and
# test-server, which run it whole, check its totals.
.PHONY: test-server-state test-server-secrecy test-server-secrecy-even test-server-secrecy-odd test-server-leaks test-server-sim test-server-other
test-server-state: test-database testrun
	cd server && $(RACE_TEST) -skip '^(TestNonInterference$$|TestPlantedLeaks)' ./internal/sim/state

test-server-secrecy: testrun
	cd server && $(RACE_TEST) -run '^TestNonInterference$$' ./internal/sim/state

test-server-secrecy-even: testrun
	cd server && $(RACE_TEST) -run '^TestNonInterference$$/^pairs$$/[02468]$$' ./internal/sim/state

test-server-secrecy-odd: testrun
	cd server && $(RACE_TEST) -run '^TestNonInterference$$/^pairs$$/[13579]$$' ./internal/sim/state

test-server-leaks: testrun
	cd server && $(RACE_TEST) -run '^TestPlantedLeaks' ./internal/sim/state

test-server-sim: testrun
	cd server && $(RACE_TEST) $$(go list ./internal/sim/... | grep -v '/internal/sim/state$$')

test-server-other: test-database testrun
	cd server && $(RACE_TEST) $$(go list ./... | grep -v /internal/sim/)

test-web: ## Run web client tests
	$(WEB) run test

cover: cover-server cover-web ## Run tests and fail if coverage is too low

# Runs without the race detector, which makes counting very slow. test-server covers races. In two parts, which
# CI measures side by side: the tests of sim/state need about as much processor time as all others together.
# Every package is in exactly one part and is only measured by its own tests, so the parts add up to the whole.
COVER_TEST := mkdir -p bin && $(GO_TEST_RUN) go test -count=1 -timeout 15m

cover-server: cover-server-state cover-server-other ## Go tests with a coverage minimum
	@$(MAKE) --no-print-directory cover-server-check

.PHONY: cover-server-state cover-server-other cover-server-check
cover-server-state: test-database testrun
	cd server && $(COVER_TEST) -coverprofile=bin/coverage-state.out ./internal/sim/state

cover-server-other: test-database testrun
	cd server && $(COVER_TEST) -coverprofile=bin/coverage-other.out $$(go list ./... | grep -v '/internal/sim/state$$')

# Counts the statements of both parts together, leaving out generated code. A profile line ends in
# "<statements> <times run>". A missing part fails, so that the minimum always holds for all of the code.
cover-server-check:
	@cd server && for part in state other; do \
		test -s bin/coverage-$$part.out || { echo "server/bin/coverage-$$part.out is missing. Run 'make cover-server-$$part'." >&2; exit 1; }; \
	done
	@cd server && awk -v min=$(COVER_MIN) 'FNR > 1 && $$1 !~ /\/internal\/gen\// { all += $$2; if ($$3 > 0) hit += $$2 } \
		END { if (!all) { print "No statements measured."; exit 1 } \
		pct = 100 * hit / all; printf "Server coverage: %.1f%% (minimum %d%%)\n", pct, min; exit pct < min }' \
		bin/coverage-state.out bin/coverage-other.out

cover-web: ## Web tests with a coverage minimum (set in web/vite.config.ts)
	$(WEB) run test --coverage

.PHONY: bench
bench: ## Measure the ticks of a full match, see tests/load/README.md
	cd server && go run ./cmd/loadbench

.PHONY: simulate
# Built and then started, because `go run` does not wait for the results after Ctrl-C.
simulate: ## Play matches of bots at full speed and print the results as JSON, for example ARGS="-matches 4 -nations 8 -levels medium,hard"
	@cd server && go build -o bin/simulate ./cmd/simulate && exec bin/simulate $(ARGS)

.PHONY: bot-levels
# Few matches only show that the order is not turned around. The full check of the levels takes about 4 hours:
# make bot-levels BOT_LEVELS_MATCHES=100 BOT_LEVELS_LEAST=65
bot-levels: ## Let each level of bots play against the next higher one, which must win. Takes about 12 minutes
	cd server && go build -o bin/simulate ./cmd/simulate
	@cd server && for pair in easy,medium medium,hard hard,insane; do \
		bin/simulate -compare $$pair -seed $(or $(BOT_LEVELS_SEED),1) -matches $(or $(BOT_LEVELS_MATCHES),4) -least $(or $(BOT_LEVELS_LEAST),50) \
			> bin/levels-$$pair.json || exit 1; \
	done

.PHONY: bot-leanings
# The table in docs/design/architecture.md: make bot-leanings BOT_LEANINGS_SEED=82001 BOT_LEANINGS_MATCHES=180
bot-leanings: ## Let bots play nations with and without their leaning, and say what it changes. Takes about 20 minutes
	cd server && go build -o bin/simulate ./cmd/simulate
	cd server && bin/simulate -leanings -levels easy,medium,hard,insane -seed $(or $(BOT_LEANINGS_SEED),1) -matches $(or $(BOT_LEANINGS_MATCHES),20) > bin/leanings.json

.PHONY: balance balance-short
BALANCE_LEVELS ?= hard,insane
# With 112 matches a path that has a third of the victories can be proven to be below 45%, see tests/balance/README.md. With half
# as many it cannot.
# Nations near each other, so that there is land to take. Every other one expands without control.
EXPANSION_SEATS := france:hard,castile_and_aragon:hard,austria:hard,venice:hard,portugal:hard,england:hard,poland_lithuania:hard,muscovy:hard,ottoman_empire:hard,mamluk_sultanate:hard,denmark:hard,safavid_persia:hard
# Both parts run, also if the first one breaks a limit. The results are in server/bin/balance.json and expansion.json. Each
# match is also in a .jsonl file there as soon as it is over: the same command goes on from it after a stop. It refuses the
# file once the code, the content or the options are others. Then delete it.
balance: ## Say how often each nation and path wins, and whether uncontrolled expansion pays. Fails if a limit is broken. Takes 3 to 4 hours
	cd server && go build -buildvcs=false -o bin/simulate ./cmd/simulate
	@cd server && code=0; \
	bin/simulate -balance -one-level -levels $(BALANCE_LEVELS) -parallel $(or $(BALANCE_PARALLEL),6) -seed $(or $(BALANCE_SEED),1) -matches $(or $(BALANCE_MATCHES),112) -results bin/balance$(BALANCE_NAME).jsonl > bin/balance$(BALANCE_NAME).json || code=1; \
	bin/simulate -expansion -seats $(EXPANSION_SEATS) -parallel $(or $(BALANCE_PARALLEL),6) -seed $(or $(EXPANSION_SEED),$(BALANCE_SEED),1) -matches $(or $(EXPANSION_MATCHES),24) -results bin/expansion$(BALANCE_NAME).jsonl > bin/expansion$(BALANCE_NAME).json || code=1; \
	exit $$code

balance-short: ## The same with few matches, which find only large faults. Takes about 15 minutes
	@$(MAKE) balance BALANCE_MATCHES=12 EXPANSION_MATCHES=4 BALANCE_NAME=-short

.PHONY: bot-trial
# The length has its default here and not in a variable, which would reach the tests of every other target.
bot-trial: ## Let the bots play all nations alone for 7 days, and 16 together for one, then time their decisions at war. Takes about 10 minutes
	cd server && BOT_TRIAL_DAYS=$(or $(BOT_TRIAL_DAYS),7) go test -count=1 -v -timeout 2h -run '^(TestAloneForAWholeMatch|TestAllSeatsForADay|TestDecisionTimesAtWar)$$' ./internal/bots/trial

.PHONY: bot-caretaker
bot-caretaker: ## Leave 50 nations to a caretaker for 5 days, in peace, wars and debts, and compare with nobody. Takes about 35 minutes
	cd server && BOT_CARETAKER_DAYS=$(or $(BOT_CARETAKER_DAYS),5) go test -count=1 -v -timeout 6h -run '^TestFiftyCaretakers$$' ./internal/bots/trial

.PHONY: bot-signals
bot-signals: test-database ## Let 16 bots play two matches of 7 days as if they were people, and count the abuse signals. Takes about 8 minutes
	cd server && SIGNAL_TRIAL_HOURS=$(or $(SIGNAL_TRIAL_HOURS),168) go test -count=1 -v -timeout 2h -run '^TestBotMatchesRaiseAlmostNothing$$' ./internal/anticheat

.PHONY: hostile hostile-attacks
# Not in `check`, which has the same attacks with few seeds. See tests/load/README.md. HOSTILE_SEED is the first seed, and
# HOSTILE_ROUNDS multiplies how many there are. Like BOT_TRIAL_DAYS they have their defaults here. The last part has a real clock
# and real connections, a process for each attack so that they can run side by side, and leaves out the two attacks that the
# limits make last for more than a quarter of an hour.
hostile: test-database testrun ## Attack a server of its own on this computer with forged, broken, repeated and far too many messages. Takes about 15 minutes
	@$(TEST_RUN) $(MAKE) --no-print-directory hostile-attacks

hostile-attacks:
	cd server && go build ./... && go test -c -o bin/hostile.test ./cmd/gameserver
	cd server && HOSTILE_ROUNDS=$(or $(HOSTILE_ROUNDS),20) go test -count=1 -v -timeout 2h -run '^TestHostile' ./internal/sim/state ./cmd/gameserver
	cd server && go test -run '^$$' -fuzz '^FuzzClientMessage$$' -fuzztime $(or $(HOSTILE_FUZZ),2m) -fuzzminimizetime 5x ./internal/gateway
	cd server && go test -run '^$$' -fuzz '^FuzzCommand$$' -fuzztime $(or $(HOSTILE_FUZZ),2m) -fuzzminimizetime 5x ./internal/sim/state
	@cd server/cmd/gameserver && pids=; code=0; \
	for attack in 'Client$$/^forged_identity$$' 'Client$$/^replay$$' 'Client$$/^message_flood$$' 'Client$$/^socket_flood$$' 'Client$$/^slow_client$$' 'Client$$/^agent_endpoint$$' 'ClientWhoResigned$$'; do \
		HOSTILE_CLOCK=real HOSTILE_ROUNDS=1 ../../bin/hostile.test -test.v -test.timeout 20m -test.run "^TestHostile$$attack" & pids="$$pids $$!"; \
	done; \
	for pid in $$pids; do wait $$pid || code=1; done; exit $$code

.PHONY: agent-match
# `check` has the same with 5 minutes, in which nothing happens that comes once an hour. At most 10080 minutes, which are 7 days.
agent-match: test-database testrun ## Let three agents without a model play a match of 70 minutes through /mcp, and replay its log. Takes about 80 seconds
	cd server && AGENT_MATCH_MINUTES=$(or $(AGENT_MATCH_MINUTES),70) $(TEST_RUN) go test -count=1 -v -timeout 12h -run '^TestAgentsPlayAWholeMatch$$' ./cmd/gameserver

.PHONY: agents
# Not in `check`, because it downloads the client. See tests/agents/README.md.
agents: test-database testrun ## Connect a real MCP client to a game server and a Keycloak of its own. Takes about a minute
	$(TEST_RUN) python3 tests/agents/run.py

.PHONY: test-e2e lint-e2e
E2E := pnpm --dir tests/e2e
# Extra Playwright arguments, for example E2E_ARGS="home.spec.ts --headed".
E2E_ARGS ?=

test-e2e: build test-database testrun ## Run the browser tests on free ports, beside anything already running. Needs `make up`
	$(E2E) install --frozen-lockfile
	$(E2E) exec playwright install --only-shell chromium
	cd server && go build -o bin/e2edb ./cmd/e2edb && go build -tags e2e -o bin/gameserver-e2e ./cmd/gameserver
	$(TEST_RUN) $(E2E) exec playwright test $(E2E_ARGS)

lint-e2e: ## Type-check and lint the browser tests
	$(E2E) install --frozen-lockfile
	$(E2E) run typecheck
	cd tests/e2e && ../../web/node_modules/.bin/biome check .

.PHONY: image image-platforms test-image test-image-checks
IMAGE ?= imperyalismo-server:dev

image: ## Build the server container image
	docker build --build-context content=content --tag $(IMAGE) server

image-platforms: ## Check that the server image builds for amd64 and arm64
	docker build --build-context content=content --platform linux/amd64 --output type=cacheonly server
	docker build --build-context content=content --platform linux/arm64 --output type=cacheonly server

# Uses a free port, a read-only disk and no privileges. The container is
# disposable: Docker discards it once it stops, or the guard of the run does,
# and nothing else is touched. Needs no PostgreSQL.
test-image: image testrun ## Build the server image, start it and check it
	@$(TEST_RUN) -without=databases $(MAKE) --no-print-directory test-image-checks

test-image-checks:
	@set -euo pipefail; \
	label="IMPERYALISMO_TEST_RUN=$${IMPERYALISMO_TEST_RUN:?is unset, so nothing would clean up. Use make test-image}"; \
	id="$$(docker run --detach --rm --label "$$label" --read-only --cap-drop ALL --security-opt no-new-privileges \
		--publish 127.0.0.1::8080 $(IMAGE))"; \
	fail() { echo "FAIL: $$1" >&2; docker logs "$$id" >&2 || true; exit 1; }; \
	url="http://$$(docker port "$$id" 8080/tcp)"; \
	status="$$(curl --silent --output /dev/null --write-out '%{http_code}' \
		--retry 20 --retry-delay 1 --retry-all-errors --max-time 5 "$$url/healthz" || true)"; \
	[ "$$status" = 200 ] || fail "/healthz answered $$status"; \
	uids="$$(docker top "$$id" -eo uid,pid | awk 'NR > 1 { print $$1 }')"; \
	[ "$$uids" = 65532 ] || fail "the process runs as user '$$uids'"; \
	logs="$$(docker logs "$$id")"; \
	[[ "$$logs" == *'"endpoint":"metrics","addr":"127.0.0.1:'* ]] || fail "metrics are not private"; \
	exec 3< <(docker wait "$$id"); sleep 1; \
	docker stop --time 15 "$$id" > /dev/null; \
	read -r code <&3; \
	[ "$$code" = 0 ] || fail "SIGTERM ended the server with code $$code"; \
	usage="$$(docker run --rm --label "$$label" --network none --entrypoint /migrate $(IMAGE) 2>&1 || true)"; \
	[[ "$$usage" == *"usage: migrate up|down"* ]] || fail "/migrate answered: $$usage"; \
	echo "The image is healthy, not root, keeps metrics private, stops on SIGTERM and can migrate."

lint: ## Format and lint every tracked file
	pre-commit run --all-files

$(BUF):
	@echo "buf is not installed. Run 'make setup' first." >&2; exit 1

generate: $(BUF) ## Generate Go and TypeScript code from proto/
	$(BUF) generate

map: ## Generate content/map from the tables in server/cmd/mapgen, and the client's copy
	cd server && go run ./cmd/mapgen
	$(WEB) run map

assets: ## Draw the placeholder visuals and sounds in web/public/assets
	$(WEB) run assets

units: ## Tell the client the class of each unit type in content/units
	$(WEB) run units

.PHONY: guide
guide: ## Write docs/guides/mcp.md from the guide for players in the web client
	$(WEB) exec vitest run src/features/agents/guide.test.ts --update

# Compares a fresh copy with the working tree, so uncommitted work is judged as it is and never changed.
proto-check: $(BUF) ## Lint proto/ and fail if generated code is stale
	$(BUF) lint
	$(BUF) format --diff --exit-code
	$(BUF) generate --output $(PROTO_TMP)
	@stale=; for dir in server/internal/gen web/src/net/gen; do \
		diff -ruN "$$dir" "$(PROTO_TMP)/$$dir" || stale=1; \
	done; \
	if [ -n "$$stale" ]; then echo "Generated code is stale. Run 'make generate'." >&2; exit 1; fi; \
	echo "Generated code is up to date."

# Compares with the commit this branch started from, so newer work on the base is not seen as removed.
proto-breaking: $(BUF) ## Fail if proto/ breaks compatibility with main
	@set -e; \
	base="$$(git merge-base HEAD "$(PROTO_BASE)")" || \
		{ echo "Cannot find where this branch left $(PROTO_BASE). Fetch it with full history." >&2; exit 1; }; \
	files="$$(git ls-tree -r --name-only "$$base" -- proto)"; \
	if ! grep -q '\.proto$$' <<< "$$files"; then \
		echo "No proto files in $(PROTO_BASE) yet, nothing to compare."; exit 0; \
	fi; \
	mkdir -p $(PROTO_TMP); \
	git archive --output $(PROTO_TMP)/base.tar "$$base" -- buf.yaml proto; \
	$(BUF) breaking --against $(PROTO_TMP)/base.tar; \
	echo "No breaking changes since $$base."

check: lint lint-e2e proto-check proto-breaking test-server cover build test-e2e test-image image-platforms ## Run everything CI must pass

clean: ## Remove build output
	rm -rf server/bin server/coverage.out web/dist web/coverage
