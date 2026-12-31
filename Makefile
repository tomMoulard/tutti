# The commands of the repository. AGENTS.md explains them.
MAKEFLAGS += --no-print-directory
tool = go tool -modfile=tools/$(1)/go.mod

.PHONY: test-update test-backup check check-static check-tests static programs gen gen-buf gen-sql gen-check db node_modules lint-go lint-bridges lint-ts lint-proto type-client type-e2e test build web bin e2e dev fmt

## check: the only gate. It runs the independent parts at the same time, and
## then the browser tests alone, because the two compete for the CPU. At the
## end, it makes sure that the tests run 95% of the code.
check: node_modules
	$(MAKE) gen-check
	$(MAKE) -j$(JOBS) static programs
	$(MAKE) e2e-only
	./scripts/check-coverage.sh

## check-static, check-tests: the two halves of the gate. The CI splits
## check-tests again: .github/workflows/check.yml has the parts.
check-static: node_modules
	$(MAKE) gen-check
	$(MAKE) -j$(JOBS) static
check-tests: node_modules
	$(MAKE) -j$(JOBS) programs
	$(MAKE) e2e-only
	./scripts/check-coverage.sh

static: lint-go lint-bridges lint-ts lint-proto type-client type-e2e test-update test-backup
programs: test test-bridges web bin bridges web-cover bin-cover contacts-app android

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
test-update:
	./scripts/test-update.sh
test-backup:
	./scripts/test-backup.sh
lint-ts:
	pnpm exec biome ci .
lint-proto:
	$(call tool,buf) buf lint
type-client:
	pnpm --filter @tutti/client typecheck
type-e2e:
	pnpm --filter @tutti/e2e typecheck
test: db
	rm -rf coverage/go-unit && mkdir -p coverage/go-unit
	go test -race -cover $(coverpkg) ./... -args -test.gocoverdir=$(CURDIR)/coverage/go-unit
## test-bridges: the tests of the other module. The two profiles become one.
test-bridges:
	mkdir -p coverage
	cd bridges && go test -race -covermode=atomic -coverpkg=./... -coverprofile=../coverage/bridges.txt ./...
web:
	pnpm --filter @tutti/client build
bin:
	go build -o bin/ ./cmd/...

## bridges: the programs for WhatsApp, Signal, SMS, LinkedIn, Instagram, Messenger, Google Voice, X, Google Chat, and Discord.
## Their license is not the license of the hub, so they are a separate module.
.PHONY: bridges test-bridges
bridges:
	mkdir -p bin/bridges
	./scripts/get-googlechat-key.sh bridges/googlechat/key/key.txt
	cd bridges && go build -o ../bin/bridges/ ./whatsapp ./sms ./linkedin ./instagram ./messenger ./gvoice ./x ./googlechat ./discord ./signal

## web-cover, bin-cover: the same code, but it counts which statements run. The
## browser tests use these builds.
.PHONY: web-cover bin-cover
coverpkg = -covermode=atomic -coverpkg=./internal/...,./cmd/...
web-cover:
	pnpm --filter @tutti/client build:cover
bin-cover:
	go build -cover $(coverpkg) -o bin/cover/ ./cmd/hub ./cmd/mailserver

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

## android: the app for a phone. It only shows the web app of the server, so it
## needs a new build only after a change in apps/android. The phone gets it at
## /tutti.apk. SERVER is the only address that the app opens.
.PHONY: android
android: bin/Tutti.apk
bin/Tutti.apk: scripts/build-android.sh apps/apple/logins.txt $(shell find apps/android -type f -not -path "*/test/*")
	./scripts/build-android.sh

## mac: the app for a Mac, also a window for the web app of the server.
.PHONY: mac
mac: bin/Tutti-mac.zip
bin/Tutti-mac.zip: scripts/build-mac.sh $(shell find apps/mac apps/apple -type f)
	./scripts/build-mac.sh

## ios: makes sure that the iPhone app builds. It needs Xcode.
.PHONY: ios
ios:
	./scripts/build-ios.sh

.PHONY: e2e-only
e2e-only: db
	pnpm --filter @tutti/e2e test
## e2e: the browser tests with a new build.
e2e: web web-cover bin-cover e2e-only

## dev: the hub with simulated networks and example data, on port 7800.
dev: node_modules db web bin
	./bin/hub -fake -seed

## run: the hub with your real accounts, on port 7801. It has its own database,
## which "docker compose down -v" does not delete.
.PHONY: run
run: node_modules web bin bridges contacts-app android
	docker compose -f compose.live.yaml up -d --wait --quiet-pull postgres
	-docker compose -f compose.live.yaml up -d --quiet-pull translate
	-./scripts/get-whisper.sh .tutti/whisper.bin
	-./scripts/get-signal-cli.sh bin/bridges/signal-cli
	set -a; for f in google firebase apple telegram teams giphy; do [ ! -f .tutti/$$f.env ] || . ./.tutti/$$f.env; done; set +a; \
	TUTTI_DATABASE_URL=postgres://tutti:tutti@127.0.0.1:55434/tutti \
		TUTTI_TRANSLATE_URL=http://127.0.0.1:55435 TUTTI_WHISPER_MODEL=.tutti/whisper.bin \
		./bin/hub -addr 0.0.0.0:7801 -key-file .tutti/live.key

## fmt: formats all the code.
fmt:
	$(call tool,lint) golangci-lint fmt
	cd bridges && go tool -modfile=../tools/lint/go.mod golangci-lint fmt
	pnpm exec biome check --write .
	$(call tool,buf) buf format -w
