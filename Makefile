GO ?= go
GOLANGCI_LINT ?= golangci-lint
VERSION ?= dev
COMMIT ?= $(shell git rev-parse --short HEAD)
DATE ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
FUZZTIME ?= 30s
RACE ?= 1

VERSION_PKG := github.com/watchet-dev/watchet/internal/version
LDFLAGS := -s -w -X $(VERSION_PKG).Version=$(VERSION) -X $(VERSION_PKG).Commit=$(COMMIT) -X $(VERSION_PKG).Date=$(DATE)
# IDs whose tests run in `make test`: the unit job enforces them on every push. The CI `trace` job and
# `make verify` check every ID over the results of all test levels.
IMPLEMENTED := S0-ARCH-,S0-TRC-,S0-CI-2,S0-CI-3,S0-CLK-,S0-RL-,S0-RED-1,S0-RED-2,S0-RED-3,S0-RED-4,S0-DB-1,S0-DB-2,S0-DB-3,S0-DB-4,S0-DB-5,S0-DB-6,S0-DB-7,S0-DB-9,S0-DB-10,S0-DB-11,S0-DB-12,S0-DB-14,S0-DB-15,S0-DB-16,S0-DB-17,S0-DB-18,S0-DB-19,S0-DB-20,S0-DB-21,S0-STORE-1,S0-MIG-1,S0-MIG-2,S0-MIG-3,S0-MIG-4,S0-MIG-5,S0-STORE-2,S0-STORE-3,S0-STORE-4,S0-STORE-5,S0-KEY-1,S0-KEY-2,S0-KEY-3,S0-KEY-4,S0-KEY-5,S0-KEY-6,S0-KEY-7,S0-KEY-8,S0-KEY-9,S0-KEY-10,S0-KEY-12,S0-CFG-,S0-RUN-1,S0-RUN-2,S0-LOG-1,S0-LOG-3,S0-LOG-4,S0-JOB-1,S0-JOB-2,S0-JOB-3,S0-JOB-4,S0-JOB-5,S0-HLT-1,S0-HLT-2,S0-HLT-3,S0-HTTP-1,S0-HTTP-3,S0-HTTP-4,S0-HTTP-5,S0-HTTP-6,S0-HTTP-7,S0-HTTP-8,S0-HTTP-9,S0-HTTP-10,S0-HTTP-11,S0-HTTP-12,S0-HTTP-13,S0-HTTP-14,S0-HTTP-15,S0-HTTP-16,S0-HTTP-17,S0-HTTP-18,S0-STORE-6,S0-LOG-2,S0-TOK-1,S0-AUTH-1,S0-AUTH-2,S0-AUTH-3,S0-AUTH-4,S0-AUTH-5,S0-AUTH-6,S0-AUTH-7,S0-AUTH-8,S0-AUTH-9,S0-AUTH-11,S0-AUTH-12,S0-AUTH-17,S0-AUTH-18,S0-AUTH-19,S0-AUTH-20,S0-ACC-1,S0-ACC-2,S0-HTTP-19,S0-RED-5,S0-RED-6,S0-SETUP-,S0-AUTH-10,S0-AUTH-13,S0-AUTH-14,S0-AUTH-15,S0-AUTH-16
IMPLEMENTED := $(strip $(IMPLEMENTED)),S0-WS-,S0-MEM-,S0-INV-,S0-USR-
IMPLEMENTED := $(IMPLEMENTED),S0-SET-,S0-OBS-,S0-HB-1,S0-HB-2,S0-JOB-6,S0-ARCH-11
IMPLEMENTED := $(IMPLEMENTED),S0-BAK-,S0-KEY-11,S0-HLT-4,S0-CLI-2,S0-CLI-3,S0-AUD-,S0-MAT-,S0-HTTP-2
IMPLEMENTED := $(IMPLEMENTED),S0-WEB-,S0-DIST-3,S0-RUN-7
PREFIX ?=
VERIFYING ?= 0
TAGGED_RESULTS = $(sort $(wildcard dist/test-*.json))
TRACE_RESULTS = dist/test.json$(foreach result,$(TAGGED_RESULTS),$(comma)$(result))
comma := ,
empty :=
space := $(empty) $(empty)
TRACE_FLAGS = $(if $(filter 1,$(RELEASE)),-release) $(if $(PREFIX),-prefix '$(PREFIX)',$(if $(filter-out 1,$(VERIFYING)),-required '$(IMPLEMENTED)'))

.PHONY: build agents build-all test lint itest proxytest memtest fuzz trace size web dev verify build-agent-hub build-failmigration test-agents

build:
	mkdir -p dist
	CGO_ENABLED=0 $(GO) build -trimpath -ldflags '$(LDFLAGS)' -o dist/watchet ./cmd/hub

test:
	mkdir -p dist
	@$(GO) test $(if $(filter-out 0,$(RACE)),-race) -shuffle=on -count=1 -coverpkg=./internal/... -coverprofile=dist/coverage.out -json ./... >dist/test.json || { cat dist/test.json; exit 1; }
	@awk '/"Action":"(pass|fail)"/ && !/"Test":/ {print}' dist/test.json
	@sh tools/coverage.sh dist/coverage.out

lint:
	$(GOLANGCI_LINT) run ./...
	$(GOLANGCI_LINT) fmt --diff
	$(GO) mod tidy -diff
	$(GO) mod verify
	$(GO) tool govulncheck ./...
	@output=$$($(GO) tool deadcode -test ./...) && { if [ -n "$$output" ]; then echo "$$output"; exit 1; fi; }

trace:
	@if [ ! -f dist/test.json ]; then $(MAKE) test; fi
	$(GO) run ./tools/trace -results "$(subst $(space),,$(TRACE_RESULTS))" $(TRACE_FLAGS)

web:
	@if [ -f web/package.json ]; then cd web && pnpm build; else echo 'web/package.json absent, skipping web build'; fi

dev:
	$(GO) run ./cmd/hub serve --dev --dir ./wt_data

verify: lint test
	$(MAKE) itest VERIFYING=1
	$(MAKE) memtest VERIFYING=1
	$(MAKE) fuzz FUZZTIME=5s VERIFYING=1
	$(MAKE) size test-agents VERIFYING=1
	$(MAKE) proxytest VERIFYING=1
	$(MAKE) trace PREFIX= VERIFYING=1 RELEASE=$(RELEASE)

agents:
	@sh tools/agents.sh "$(GO)" "$(LDFLAGS)"

build-all: agents
	$(MAKE) web
	mkdir -p dist
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 $(GO) build -tags agents -trimpath -ldflags '$(LDFLAGS)' -o dist/watchet-linux-amd64 ./cmd/hub
	CGO_ENABLED=0 GOOS=linux GOARCH=arm64 $(GO) build -tags agents -trimpath -ldflags '$(LDFLAGS)' -o dist/watchet-linux-arm64 ./cmd/hub
	CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 $(GO) build -tags agents -trimpath -ldflags '$(LDFLAGS)' -o dist/watchet-darwin-arm64 ./cmd/hub

size: build-all
	$(MAKE) build
	$(call tagged_test,size,./tools/size)

build-agent-hub: agents
	mkdir -p dist
	CGO_ENABLED=0 $(GO) build -tags agents -trimpath -ldflags '$(LDFLAGS)' -o dist/watchet-agents ./cmd/hub

build-failmigration:
	mkdir -p dist
	CGO_ENABLED=0 $(GO) build -tags failmigration -trimpath -ldflags '$(LDFLAGS)' -o dist/watchet-failmigration ./cmd/hub

test-agents: agents
	$(call tagged_test,agents,./internal/hub/agentdist)

itest: build build-agent-hub build-failmigration
	$(call tagged_test,itest,./test/acceptance,$(ITEST_FLAGS))

memtest: build build-agent-hub
	$(call tagged_test,memtest,./tools/memtest,$(MEMTEST_FLAGS))

tagged_test = @bash -o pipefail -c '$(GO) test -json -shuffle=on -count=1 $(if $(filter-out 0,$(RACE)),-race) -tags $(1) $(2) $(3) | tee dist/test-$(1).json'

proxytest:
	mkdir -p dist
	$(call tagged_test,proxytest,./test/proxy,$(PROXYTEST_FLAGS))

PKG ?= ./internal/...

fuzz:
	@set -eu; packages=$$($(GO) list $(PKG)); for package in $$packages; do \
		tests=$$($(GO) test -list '^Fuzz' "$$package"); \
		for target in $$(printf '%s\n' "$$tests" | awk '/^Fuzz/'); do \
			echo "Fuzzing $$package/$$target"; \
			$(GO) test -run '^$$' -fuzz "^$$target$$" -fuzztime "$(FUZZTIME)" "$$package"; \
		done; \
	done

# Run the hub in Docker (compose.yaml; docs/install.md, "Everyday commands"). `-f` keeps a host's compose
# wrapper out of the way: the hub publishes its own port and checks Host and Origin against its public URL.
-include .env
HUB_DATA = $(or $(WATCHET_DATA),data)
COMPOSE = WATCHET_UID=$$(id -u) WATCHET_GID=$$(id -g) WATCHET_VERSION='$(VERSION)' WATCHET_COMMIT='$(COMMIT)' \
	WATCHET_DATE="$$(git log -1 --format=%cI)" docker compose -f compose.yaml
HUB = $(COMPOSE) exec watchet /watchet

.PHONY: help up down restart logs ps admin backup backups cli cli-offline

help:
	@printf '%s\n' \
		'make up        build the image from this checkout and start the hub' \
		'make admin     create an admin (asks for email, name, password)' \
		'make logs      follow the log (Ctrl-C to stop)' \
		'make ps        container state and health' \
		'make restart   restart the hub' \
		'make down      stop and remove the container (the data dir stays)' \
		'make backup    create a self-backup now' \
		'make backups   list self-backups' \
		"make cli ARGS='user list'   any other CLI command" \
		"make cli-offline ARGS='key reencrypt'   a command that needs the hub stopped (after make down)"

up:
	mkdir -p -m 0700 '$(HUB_DATA)'
	$(COMPOSE) up -d --build --wait
	@echo "watchet is up: $$($(COMPOSE) config | sed -n 's/^ *WATCHET_PUBLIC_URL: //p')"

down:
	$(COMPOSE) down

restart:
	$(COMPOSE) restart watchet

logs:
	$(COMPOSE) logs -f --tail=100 watchet

ps:
	$(COMPOSE) ps

# The password goes to the CLI on stdin, never in argv.
admin:
	@trap 'stty echo 2>/dev/null' EXIT; trap 'exit 130' INT; \
	printf 'email: '; read -r email; printf 'name: '; read -r name; \
	stty -echo 2>/dev/null; printf 'password (10+ characters): '; read -r password; \
	printf '\nrepeat the password: '; read -r again; stty echo 2>/dev/null; echo; \
	[ "$$password" = "$$again" ] || { echo 'the passwords differ'; exit 1; }; \
	printf '%s\n' "$$password" | $(COMPOSE) exec -T watchet /watchet user create-admin "$$email" --name "$$name" --password-stdin

backup:
	$(HUB) backup create

backups:
	$(HUB) backup list

cli:
	$(HUB) $(ARGS)

# For backup restore and key reencrypt, which refuse to run while the hub runs.
cli-offline:
	$(COMPOSE) run --rm --no-deps watchet $(ARGS)
