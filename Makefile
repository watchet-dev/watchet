GO ?= go
GOLANGCI_LINT ?= golangci-lint
SHELLCHECK ?= shellcheck
# The release version: the nearest v* tag without the "v", plus "-N-g<hash>" for commits after it; "dev"
# without a tag. Releasing is `git tag vX.Y.Z && git push --tags`.
ifndef VERSION
VERSION := $(or $(shell git describe --tags --match 'v[0-9]*' 2>/dev/null | sed 's/^v//'),dev)
endif
COMMIT ?= $(shell git rev-parse --short HEAD)
DATE ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
FUZZTIME ?= 30s
RACE ?= 1
# The race detector also turns on the compiler's checks of unsafe pointers. In the C code of SQLite, translated to Go, they
# took over a third of the time of the tests and say nothing about this project; CHECKPTR=1 keeps them (nightly in CI).
CHECKPTR ?= 0
RACE_FLAGS = $(if $(filter-out 0,$(RACE)),-race $(if $(filter 0,$(CHECKPTR)),-gcflags=modernc.org/...=-d=checkptr=0))

VERSION_PKG := github.com/watchet-dev/watchet/internal/version
LDFLAGS := -s -w -X $(VERSION_PKG).Version=$(VERSION) -X $(VERSION_PKG).Commit=$(COMMIT) -X $(VERSION_PKG).Date=$(DATE)
# Untagged IDs that no CI job tests, under the target that does. `make trace` requires a passing test for every other one, those
# of a new stage included; with the results of `make verify`, which runs these targets too, it has no exceptions.
# size
CI_UNTESTED := S0-2,S0-CI-4,S0-DIST-5
# test-storage
CI_UNTESTED := $(CI_UNTESTED),S3-DB-5
# proxytest
CI_UNTESTED := $(CI_UNTESTED),S0-A14,S0-DEP-1,S0-DEP-2,S0-DEP-3
# installtest
CI_UNTESTED := $(CI_UNTESTED),S1-A15,S13-A1
# acceptance-stage5 and itest-backup
CI_UNTESTED := $(CI_UNTESTED),S5-3,S5-5,S5-A1,S5-A2,S5-A4,S5-A7,S5-A8,S5-A9,S5-PWD-5
# itest-s3 and itest-sftp
CI_UNTESTED := $(CI_UNTESTED),S14-A1,S14-A2,S14-A3,S19-A1,S19-A2
CI_ONLY ?= 0
PREFIX ?=
VERIFYING ?= 0
TAGGED_RESULTS = $(sort $(wildcard dist/test-*.json))
TRACE_RESULTS = dist/test.json$(foreach result,$(TAGGED_RESULTS),$(comma)$(result))
comma := ,
empty :=
space := $(empty) $(empty)
TRACE_FLAGS = $(if $(filter 1,$(RELEASE)),-release) $(if $(PREFIX),-prefix '$(PREFIX)') $(if $(filter 1,$(CI_ONLY)),-except '$(CI_UNTESTED)')

.PHONY: build agents build-all test lint itest proxytest memtest fuzz trace size notices web webcheck run verify build-alerttest-hub build-failmigration

build:
	mkdir -p dist
	CGO_ENABLED=0 $(GO) build -trimpath -ldflags '$(LDFLAGS)' -o dist/watchet ./cmd/hub

# TEST_P: packages tested at once. Go's default (one per core) starved the timing-sensitive tests on the Pi; 3 held
# once fixtures stopped hashing at the production cost (owner, 2026-12-16).
TEST_P ?= 3
# -timeout: under the race detector on a slow CI runner the database packages need more than Go's 10 minutes.
# The test binaries of one run share the database that the first of them migrates (test/migrated).
TEST_DATABASES := $(CURDIR)/dist/test-databases
SUITE = rm -rf '$(TEST_DATABASES)' && mkdir -p '$(TEST_DATABASES)' && WATCHET_TEST_DATABASES='$(TEST_DATABASES)' $(GO) test -p $(TEST_P) $(RACE_FLAGS) -timeout 20m -shuffle=on -count=1 -coverpkg=./internal/... -json
test: test-sites restic-bin
	mkdir -p dist
	@$(SUITE) -coverprofile=dist/coverage.out ./... >dist/test.json || { sh tools/failures.sh 500 dist/test.json; exit 1; }
	@awk '/"Action":"(pass|fail)"/ && !/"Test":/ {print}' dist/test.json
	@sh tools/coverage.sh dist/coverage.out

# `make test` in SHARDS parts, for CI jobs that run at the same time (S0-CI-1): part SHARD, then in one more job, with
# the files of every part in dist/, their results together and the coverage gates.
SHARDS ?= 3
.PHONY: test-shard merge-shards
test-shard: restic-bin
	mkdir -p dist
	@set -eu; packages=$$($(GO) list ./...); packages=$$(printf '%s\n' "$$packages" | sh tools/shard.sh '$(SHARD)' $(SHARDS)); \
	test -n "$$packages"; \
	$(SUITE) -coverprofile=dist/shard-$(SHARD).out $$packages >dist/shard-$(SHARD).json || { sh tools/failures.sh 500 dist/shard-$(SHARD).json; exit 1; }
	@awk '/"Action":"(pass|fail)"/ && !/"Test":/ {print}' dist/shard-$(SHARD).json

merge-shards:
	@set -eu; packages=$$($(GO) list ./...); printf '%s\n' "$$packages" | sh tools/merge-shards.sh dist
	@sh tools/coverage.sh dist/coverage.out

lint:
	$(GOLANGCI_LINT) run ./...
	$(GOLANGCI_LINT) fmt --diff
	$(GO) mod tidy -diff
	$(GO) mod verify
	$(GO) tool govulncheck ./...
	@output=$$($(GO) tool deadcode -tags alerttest -test ./...) && { if [ -n "$$output" ]; then echo "$$output"; exit 1; fi; }
	WATCHET_RENDER_INSTALL="$(CURDIR)/dist/install-agent.sh" $(GO) test -count=1 -run '^TestS8_INS_1_RenderGolden$$' ./internal/installer
	$(SHELLCHECK) -s sh dist/install-agent.sh
	WATCHET_RENDER_HUB_INSTALL="$(CURDIR)/dist/install-hub.sh" $(GO) test -count=1 -run '^TestS13_REL_1_RenderHubGolden$$' ./internal/installer
	$(SHELLCHECK) -s sh dist/install-hub.sh

trace:
	@if [ ! -f dist/test.json ] && [ "$(VERIFYING)" != 1 ]; then $(MAKE) test; fi
	$(GO) run ./tools/trace -results "$(subst $(space),,$(TRACE_RESULTS))" $(TRACE_FLAGS)

# SPA type check, lint and unit tests (vitest).
webcheck:
	cd web && pnpm run check && pnpm run lint && pnpm test

web:
	@if [ -f web/package.json ]; then cd web && pnpm build; else echo 'web/package.json absent, skipping web build'; fi

run:
	$(GO) run ./cmd/hub serve --dev --dir ./wt_data

# Every step runs even after a failure; logs and the summary of failures go to dist/verify/ (tools/verify.sh).
verify:
	@MAKE='$(MAKE)' RELEASE='$(RELEASE)' WEBCHECK='$(WEBCHECK)' sh tools/verify.sh

agents:
	@sh tools/agents.sh "$(GO)" "$(LDFLAGS)" "$(VERSION)"

build-all:
	$(MAKE) web
	mkdir -p dist
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 $(GO) build -trimpath -ldflags '$(LDFLAGS)' -o dist/watchet-linux-amd64 ./cmd/hub
	CGO_ENABLED=0 GOOS=linux GOARCH=arm64 $(GO) build -trimpath -ldflags '$(LDFLAGS)' -o dist/watchet-linux-arm64 ./cmd/hub
	CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 $(GO) build -trimpath -ldflags '$(LDFLAGS)' -o dist/watchet-darwin-arm64 ./cmd/hub

size: build-all agents
	$(MAKE) build
	$(call tagged_test,size,./tools/size)

# The committed license notices match a regeneration (S8-LIC-4). Needs the SPA build: Vite writes the package
# inventory there. To update them: make web && go run ./tools/notices
notices:
	$(GO) run ./tools/notices -check

build-alerttest-hub:
	mkdir -p dist
	CGO_ENABLED=0 $(GO) build -tags alerttest -trimpath -ldflags '$(LDFLAGS)' -o dist/watchet-alerttest ./cmd/hub

build-failmigration:
	mkdir -p dist
	CGO_ENABLED=0 $(GO) build -tags failmigration -trimpath -ldflags '$(LDFLAGS)' -o dist/watchet-failmigration ./cmd/hub

.PHONY: test-sites build-sitestest-hub test-hostproc test-storage acceptance-stage3 acceptance-stage4
build-sitestest-hub:
	mkdir -p dist
	CGO_ENABLED=0 $(GO) build -tags egresstest,alerttest -trimpath -ldflags '$(LDFLAGS)' -o dist/watchet-sitestest ./cmd/hub

# Only the tests that exist under the tag: the untagged tests of these packages already run in `make test`.
EGRESSTEST_TESTS := $(shell find internal -name '*_egresstest_test.go' -exec sed -n 's/^func \(Test[A-Za-z0-9_]*\).*/\1/p' {} + | paste -sd'|' -)
test-sites:
	mkdir -p dist
	$(call tagged_test,egresstest,./internal/hub/egress/... ./internal/hub/sites/...,-run "^($(EGRESSTEST_TESTS))$$")

test-hostproc:
	mkdir -p dist
	$(call tagged_test,hostproc,./internal/agent/metrics,-run "^TestS3_COL_9_HostProc$$")

test-storage:
	mkdir -p dist
	$(call tagged_test,storagetest,./internal/hub/hostmetrics,-run "^TestS3_DB_5")

acceptance-stage3: build-alerttest-hub build-agenttest-agent
	$(call tagged_test,itest,./test/acceptance,-run "^TestS3_.*(A1|WIRE_1)(_|$$)",stage3-itest)

acceptance-stage4: build-alerttest-hub
	$(call tagged_test,itest,./test/acceptance,-run "^TestS4_.*(A1|A2|A4|A5|A6|A7|5)(_|$$)",stage4-itest)

.PHONY: acceptance-stage5 itest-backup itest-images restic-bin
RESTIC_PIN := internal/installer/restic.go
RESTIC_VERSION := $(shell awk -F '"' '/^const ResticVersion = / {print $$2}' $(RESTIC_PIN))
RESTIC_BIN := .cache/restic/$(RESTIC_VERSION)/restic

restic-bin: $(RESTIC_BIN)

$(RESTIC_BIN): $(RESTIC_PIN)
	@set -eu; \
	arch=$$($(GO) env GOHOSTARCH); \
	sha=$$(awk -F '"' -v arch="$$arch" '$$2 == arch {print $$4}' $(RESTIC_PIN)); \
	if [ -z "$$sha" ]; then echo "unsupported restic architecture: $$arch" >&2; exit 1; fi; \
	mkdir -p "$(@D)"; \
	tmp=$$(mktemp -d "$(@D)/.download.XXXXXXXX"); \
	trap 'rm -rf "$$tmp"' EXIT; \
	file="restic_$(RESTIC_VERSION)_linux_$${arch}.bz2"; \
	curl -fSL --max-redirs 5 --proto '=https' --proto-redir '=https' \
		-o "$$tmp/$$file" "https://github.com/restic/restic/releases/download/v$(RESTIC_VERSION)/$$file"; \
	printf '%s  %s\n' "$$sha" "$$tmp/$$file" | sha256sum -c -; \
	bzip2 -dc "$$tmp/$$file" > "$$tmp/restic"; \
	chmod 0755 "$$tmp/restic"; \
	mv "$$tmp/restic" "$@"

acceptance-stage5: export WATCHET_AGENT_RESTIC = $(abspath $(RESTIC_BIN))
acceptance-stage5: export WATCHET_TEST_RESTIC = $(abspath $(RESTIC_BIN))
acceptance-stage5: export TMPDIR = $(abspath dist)
acceptance-stage5: test/acceptance/backups_test.go build-alerttest-hub build-agenttest-agent restic-bin
	$(call tagged_test,itest$(comma)stage5acceptance,./test/acceptance,-run "^TestS5_.*(A2|A4|A7)(_|$$)",stage5-itest)

.PHONY: acceptance-stage5 itest-images itest-backup
itest-images:
	docker build -t watchet-it-hostdb-debian:stage5 -f test/backup/hostdb/debian.Dockerfile test/backup/hostdb
	docker build -t watchet-it-hostdb-ubuntu:stage5 -f test/backup/hostdb/ubuntu.Dockerfile test/backup/hostdb

itest-backup: export WATCHET_TEST_RESTIC = $(abspath $(RESTIC_BIN))
itest-backup: build-alerttest-hub build-agenttest-agent restic-bin
	$(call tagged_test,dbtest,./test/backup/dbtest)

# The hub against MinIO in Docker (S14-A1...S14-A3).
.PHONY: itest-s3
itest-s3: export WATCHET_TEST_RESTIC = $(abspath $(RESTIC_BIN))
itest-s3: restic-bin
	mkdir -p dist
	$(call tagged_test,s3test,./internal/hub/backups,-run "^TestS14_A")

# The hub against OpenSSH's sftp-server (S19-A1, S19-A2).
.PHONY: itest-sftp
itest-sftp: export WATCHET_TEST_RESTIC = $(abspath $(RESTIC_BIN))
itest-sftp: restic-bin
	mkdir -p dist
	$(call tagged_test,sftpserver,./internal/hub/backups,-run "^TestS19_A")

.PHONY: installtest
installtest: build agents
	@WATCHET_INSTALLTEST=1 bash -o pipefail -c '$(GO) test -json -count=1 $(RACE_FLAGS) -tags installtest,itest ./test/install | tee dist/test-installtest.json'

.PHONY: build-agenttest-agent build-agenttest-hub
build-agenttest-agent:
	mkdir -p dist
	CGO_ENABLED=0 $(GO) build -tags agenttest -trimpath -ldflags '$(LDFLAGS)' -o dist/watchet-agent-test ./cmd/agent

build-agenttest-hub:
	mkdir -p dist
	CGO_ENABLED=0 $(GO) build -tags agenttest -trimpath -ldflags '$(LDFLAGS)' -o dist/watchet-agenttest ./cmd/hub

# The parallel tests mostly wait (for the next check, for a message that must not come), so they all run at once.
itest: build build-failmigration build-alerttest-hub build-agenttest-agent build-agenttest-hub build-sitestest-hub
	@# These builds, and a build cache just restored in CI, may still wait to be written. A hub that starts meanwhile waits for
	@# the disk in the fsync of every migration, longer than a test allows a start.
	sync
	$(call tagged_test,itest,./test/acceptance,-parallel 8 $(ITEST_FLAGS))

# The five default profiles sleep through their 60 s windows together; the default -parallel (GOMAXPROCS) would
# run them in two rounds on four cores.
memtest: export WATCHET_TEST_RESTIC = $(abspath $(RESTIC_BIN))
memtest: build agents build-agenttest-agent build-sitestest-hub restic-bin
	$(call tagged_test,memtest,./tools/memtest,-parallel 5 $(MEMTEST_FLAGS))

.PHONY: memtest-backups
memtest-backups: export WATCHET_MEMTEST_PROFILE = backups
memtest-backups: export WATCHET_TEST_RESTIC = $(abspath $(RESTIC_BIN))
memtest-backups: build build-agenttest-agent restic-bin
	$(call tagged_test,memtest,./tools/memtest,-run '^TestS5_1_S5_9_BackupsProfile$$' -timeout 90m,backups-memtest)

.PHONY: memtest-sites
memtest-sites: build-sitestest-hub
	$(call tagged_test,memtest,./tools/memtest,-run '^TestS2_1_S2_2_SitesProfile$$' -timeout 70m)

memtest-sites: export WATCHET_MEMTEST_PROFILE = sites

tagged_test = @bash -o pipefail -c '$(GO) test -json -shuffle=on -count=1 $(RACE_FLAGS) -tags $(1) $(2) $(3) | tee dist/test-$(or $(4),$(1)).json'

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

# Two hubs in Docker (compose.yaml; CONTRIBUTING.md, "Two local hubs"):
#   prod: the newest release image from ghcr.io, whatever this folder holds; port 9090, data in data/;
#   dev:  this folder as it is, uncommitted changes included; port 9091, data in data-dev/.
# `-f` keeps a host's `docker compose` wrapper that rewrites published ports out of the way: the hub publishes
# its own port and checks Host and Origin against its public URL.
-include .env
PROD_PORT = $(or $(WATCHET_PORT),9090)
DEV_PORT = $(or $(WATCHET_DEV_PORT),9091)
# The dev hub's address: WATCHET_DEV_PUBLIC_URL, or the prod address with the dev port.
DEV_URL = $(or $(WATCHET_DEV_PUBLIC_URL),$(patsubst %:$(PROD_PORT),%:$(DEV_PORT),$(WATCHET_PUBLIC_URL)))
HUB_INSTANCE ?= prod
ifeq ($(HUB_INSTANCE),dev)
HUB_DATA = $(or $(WATCHET_DEV_DATA),./data-dev)
HUB_ENV = WATCHET_IMAGE=watchet:dev WATCHET_PORT=$(DEV_PORT) WATCHET_DATA='$(HUB_DATA)' \
	WATCHET_PUBLIC_URL='$(DEV_URL)' WATCHET_HEARTBEAT_URL= WATCHET_VERSION='$(VERSION)' WATCHET_COMMIT='$(COMMIT)' \
	WATCHET_DATE="$$(git log -1 --format=%cI)"
HUB_PROJECT = watchet-dev
else
HUB_DATA = $(or $(WATCHET_DATA),data)
HUB_ENV = WATCHET_IMAGE=watchet:prod
HUB_PROJECT = watchet
endif
COMPOSE = WATCHET_UID=$$(id -u) WATCHET_GID=$$(id -g) $(HUB_ENV) docker compose -p $(HUB_PROJECT) -f compose.yaml
HUB = $(COMPOSE) exec watchet /watchet
HUB_URL = $$($(COMPOSE) config | sed -n 's/^ *WATCHET_PUBLIC_URL: //p')

.PHONY: help prod dev hub-prod-up hub-dev-up hub-down hub-restart hub-logs hub-ps hub-admin hub-backup \
	hub-backups hub-cli hub-cli-offline

help:
	@printf '%s\n' \
		'make prod        update the prod hub to the newest release image and start it' \
		'make dev         rebuild the dev hub from this folder as it is and start it' \
		'' \
		'Then, with prod- or dev- in front:' \
		'  make prod-admin     create an admin (asks for email, name, password)' \
		'  make prod-logs      follow the log (Ctrl-C to stop)' \
		'  make prod-ps        container state and health' \
		'  make prod-restart   restart the hub' \
		'  make prod-down      stop and remove the container (the data dir stays)' \
		'  make prod-backup    create a self-backup now, with a copy in the data dir' \
		'  make prod-backups   list self-backups' \
		"  make prod-cli ARGS='user list'   any other CLI command" \
		"  make prod-cli-offline ARGS='key reencrypt'   a command that needs the hub stopped (after prod-down)"

prod:
	@$(MAKE) --no-print-directory hub-prod-up HUB_INSTANCE=prod

dev:
	@$(MAKE) --no-print-directory hub-dev-up HUB_INSTANCE=dev

# Each prod-X and dev-X runs hub-X for that hub.
PROD_RUN = @$(MAKE) --no-print-directory hub-$(@:prod-%=%) HUB_INSTANCE=prod
DEV_RUN = @$(MAKE) --no-print-directory hub-$(@:dev-%=%) HUB_INSTANCE=dev

.PHONY: prod-down prod-restart prod-logs prod-ps prod-admin prod-backup prod-backups prod-cli prod-cli-offline \
	dev-down dev-restart dev-logs dev-ps dev-admin dev-backup dev-backups dev-cli dev-cli-offline

prod-down:
	$(PROD_RUN)
prod-restart:
	$(PROD_RUN)
prod-logs:
	$(PROD_RUN)
prod-ps:
	$(PROD_RUN)
prod-admin:
	$(PROD_RUN)
prod-backup:
	$(PROD_RUN)
prod-backups:
	$(PROD_RUN)
prod-cli:
	$(PROD_RUN)
prod-cli-offline:
	$(PROD_RUN)

dev-down:
	$(DEV_RUN)
dev-restart:
	$(DEV_RUN)
dev-logs:
	$(DEV_RUN)
dev-ps:
	$(DEV_RUN)
dev-admin:
	$(DEV_RUN)
dev-backup:
	$(DEV_RUN)
dev-backups:
	$(DEV_RUN)
dev-cli:
	$(DEV_RUN)
dev-cli-offline:
	$(DEV_RUN)

# prod runs the release's hub image from ghcr.io, as installs do: the newest `v*` tag, or PROD_VERSION=x.y.z. It is
# tagged watchet:prod, the image every prod-* target names, so the folder's branch and changes never reach prod.
RELEASE_IMAGE = ghcr.io/watchet-dev/watchet-hub
PROD_VERSION ?=
hub-prod-up:
	git fetch --tags origin
	mkdir -p -m 0700 '$(HUB_DATA)'
	@version='$(PROD_VERSION)'; \
	[ -n "$$version" ] || version=$$(git tag --list 'v[0-9]*' --sort=-v:refname | head -1 | sed 's/^v//'); \
	[ -n "$$version" ] || { echo 'no release tag'; exit 1; }; \
	docker pull '$(RELEASE_IMAGE)':"$$version" && docker tag '$(RELEASE_IMAGE)':"$$version" watchet:prod && \
	$(COMPOSE) up -d --no-build --wait && \
	echo "prod hub ($$version, release image) is up: $(HUB_URL)"

hub-dev-up:
	mkdir -p -m 0700 '$(HUB_DATA)'
	$(COMPOSE) up -d --build --wait
	@echo "dev hub ($$(git branch --show-current) at $$(git rev-parse --short HEAD), working tree as is) is up: $(HUB_URL)"

hub-down:
	$(COMPOSE) down

hub-restart:
	$(COMPOSE) restart watchet

hub-logs:
	$(COMPOSE) logs -f --tail=100 watchet

hub-ps:
	$(COMPOSE) ps

# The password goes to the CLI on stdin, never in argv.
hub-admin:
	@trap 'stty echo 2>/dev/null' EXIT; trap 'exit 130' INT; \
	printf 'email: '; read -r email; printf 'name: '; read -r name; \
	stty -echo 2>/dev/null; printf 'password (10+ characters): '; read -r password; \
	printf '\nrepeat the password: '; read -r again; stty echo 2>/dev/null; echo; \
	[ "$$password" = "$$again" ] || { echo 'the passwords differ'; exit 1; }; \
	printf '%s\n' "$$password" | $(COMPOSE) exec -T watchet /watchet user create-admin "$$email" --name "$$name" --password-stdin

# `backup create` writes a copy to the file it is given; /data is the hub's data dir (HUB_DATA on the host).
hub-backup:
	@name=backup-$$(date -u +%Y%m%d-%H%M%S).tar.gz; \
	$(HUB) backup create --out /data/$$name && echo "copy: $(HUB_DATA)/$$name"

hub-backups:
	$(HUB) backup list

hub-cli:
	$(HUB) $(ARGS)

# For backup restore and key reencrypt, which refuse to run while the hub runs.
hub-cli-offline:
	$(COMPOSE) run --rm --no-deps watchet $(ARGS)
