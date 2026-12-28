# The commands of the repository. AGENTS.md explains them.
MAKEFLAGS += --no-print-directory
tool = go tool -modfile=tools/$(1)/go.mod

.PHONY: check checks gen gen-buf gen-sql gen-check db node_modules lint-go lint-bridges lint-ts lint-proto type-client type-e2e test build web bin e2e dev fmt

## check: the only gate. It runs the independent parts at the same time, and
## then the browser tests alone, because the two compete for the CPU.
check: node_modules
	$(MAKE) gen-check
	$(MAKE) -j checks
	$(MAKE) e2e-only

checks: lint-go lint-bridges lint-ts lint-proto type-client type-e2e test test-bridges web bin bridges contacts-app

node_modules:
	pnpm install --frozen-lockfile --prefer-offline --silent

gen:
	$(MAKE) -j gen-buf gen-sql
gen-buf:
	$(call tool,buf) buf generate
gen-sql:
	$(call tool,sqlc) sqlc generate
gen-check:
	./scripts/check-gen.sh

db:
	docker compose up -d --wait --quiet-pull

lint-go:
	$(call tool,lint) golangci-lint run --allow-parallel-runners ./...
lint-bridges:
	cd bridges && go tool -modfile=../tools/lint/go.mod golangci-lint run --allow-parallel-runners ./...
lint-ts:
	pnpm exec biome ci .
lint-proto:
	$(call tool,buf) buf lint
type-client:
	pnpm --filter @tutti/client typecheck
type-e2e:
	pnpm --filter @tutti/e2e typecheck
test: db
	go test -race ./...
test-bridges:
	cd bridges && go test -race ./...
web:
	pnpm --filter @tutti/client build
bin:
	go build -o bin/ ./cmd/...

## bridges: the programs for WhatsApp, SMS, and LinkedIn. Their license is not
## the license of the hub, so they are a separate module.
.PHONY: bridges test-bridges
bridges:
	mkdir -p bin/bridges
	cd bridges && go build -o ../bin/bridges/ ./whatsapp ./sms ./linkedin

## contacts-app: the helper that asks for the contacts on a Mac. A new build
## makes macOS ask again, so it builds only after a change.
.PHONY: contacts-app
ifeq ($(shell uname),Darwin)
contacts-app: bin/TuttiContacts.app/Contents/MacOS/tutti-contacts
else
contacts-app:
endif
bin/TuttiContacts.app/Contents/MacOS/tutti-contacts: apps/contacts-mac/main.swift apps/contacts-mac/Info.plist
	mkdir -p $(@D)
	cp apps/contacts-mac/Info.plist bin/TuttiContacts.app/Contents/Info.plist
	swiftc -O -o $@ apps/contacts-mac/main.swift
	codesign --force --sign - bin/TuttiContacts.app

.PHONY: e2e-only
e2e-only: db
	pnpm --filter @tutti/e2e test
## e2e: the browser tests with a new build.
e2e: web bin e2e-only

## dev: the hub with simulated networks and example data, on port 7800.
dev: node_modules db web bin
	./bin/hub -fake -seed

## run: the hub with your real accounts, on port 7801. It has its own database,
## which "docker compose down -v" does not delete.
.PHONY: run
run: node_modules web bin bridges contacts-app
	docker compose -f compose.live.yaml up -d --wait --quiet-pull
	TUTTI_DATABASE_URL=postgres://tutti:tutti@127.0.0.1:55434/tutti \
		./bin/hub -addr 127.0.0.1:7801 -key-file .tutti/live.key

## fmt: formats all the code.
fmt:
	$(call tool,lint) golangci-lint fmt
	cd bridges && go tool -modfile=../tools/lint/go.mod golangci-lint fmt
	pnpm exec biome check --write .
	$(call tool,buf) buf format -w
