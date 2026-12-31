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

VERSION_PKG := github.com/watchet-dev/watchet/internal/version
LDFLAGS := -s -w -X $(VERSION_PKG).Version=$(VERSION) -X $(VERSION_PKG).Commit=$(COMMIT) -X $(VERSION_PKG).Date=$(DATE)
# IDs whose tests run in `make test`: the CI test job enforces them. `make verify` checks every ID over the
# results of all test levels.
IMPLEMENTED := S0-ARCH-,S0-TRC-,S0-CI-1,S0-CI-2,S0-CI-3,S0-CLK-,S0-RL-,S0-RED-1,S0-RED-2,S0-RED-3,S0-RED-4,S0-DB-1,S0-DB-2,S0-DB-3,S0-DB-4,S0-DB-5,S0-DB-6,S0-DB-7,S0-DB-9,S0-DB-10,S0-DB-11,S0-DB-12,S0-DB-14,S0-DB-15,S0-DB-16,S0-DB-17,S0-DB-18,S0-DB-19,S0-DB-20,S0-DB-21,S0-DB-22,S0-STORE-1,S0-MIG-1,S0-MIG-2,S0-MIG-3,S0-MIG-4,S0-MIG-5,S0-MIG-7,S0-STORE-2,S0-STORE-3,S0-STORE-4,S0-STORE-5,S0-KEY-1,S0-KEY-2,S0-KEY-3,S0-KEY-4,S0-KEY-5,S0-KEY-6,S0-KEY-7,S0-KEY-8,S0-KEY-9,S0-KEY-10,S0-KEY-12,S0-CFG-,S0-RUN-1,S0-RUN-2,S0-LOG-1,S0-LOG-3,S0-LOG-4,S0-JOB-1,S0-JOB-2,S0-JOB-3,S0-JOB-4,S0-JOB-5,S0-JOB-7,S0-JOB-8,S0-HLT-1,S0-HLT-2,S0-HLT-3,S0-HTTP-1,S0-HTTP-3,S0-HTTP-4,S0-HTTP-5,S0-HTTP-6,S0-HTTP-7,S0-HTTP-8,S0-HTTP-9,S0-HTTP-10,S0-HTTP-11,S0-HTTP-12,S0-HTTP-13,S0-HTTP-14,S0-HTTP-15,S0-HTTP-16,S0-HTTP-17,S0-HTTP-18,S0-STORE-6,S0-LOG-2,S0-TOK-1,S0-AUTH-1,S0-AUTH-2,S0-AUTH-3,S0-AUTH-4,S0-AUTH-5,S0-AUTH-6,S0-AUTH-7,S0-AUTH-8,S0-AUTH-9,S0-AUTH-11,S0-AUTH-12,S0-AUTH-17,S0-AUTH-18,S0-AUTH-19,S0-AUTH-20,S0-ACC-1,S0-ACC-2,S0-HTTP-19,S0-RED-5,S0-RED-6,S0-SETUP-,S0-AUTH-10,S0-AUTH-13,S0-AUTH-14,S0-AUTH-15,S0-AUTH-16
IMPLEMENTED := $(strip $(IMPLEMENTED)),S0-WS-,S0-MEM-,S0-INV-,S0-USR-,S0-NAV-,S0-AUTH-27
IMPLEMENTED := $(IMPLEMENTED),S0-SET-,S0-OBS-,S0-HB-1,S0-HB-2,S0-JOB-6,S0-ARCH-11
IMPLEMENTED := $(IMPLEMENTED),S0-BAK-,S0-KEY-11,S0-HLT-4,S0-CLI-2,S0-CLI-3,S0-AUD-,S0-MAT-,S0-HTTP-2
IMPLEMENTED := $(IMPLEMENTED),S0-WEB-,S0-RUN-7,S0-HTTP-20
# Stage 1 Block A by exact ID where Block B shares the prefix (S1-DB-, S1-API-, S1-MAT-, S1-WIRE-, S1-A).
STAGE1_BLOCK_A := S1-MNT-,S1-ENG-,S1-QTA-,S1-OUT-,S1-TG-,S1-EGR-,S1-NET-,S1-DSH-,S1-DB-1,S1-DB-2,S1-DB-3,S1-DB-4,S1-DB-5,S1-DB-6,S1-API-1,S1-API-2,S1-API-3,S1-API-4,S1-API-5,S1-API-6,S1-API-7,S1-API-8,S1-API-9,S1-API-10,S1-MAT-1,S1-MAT-2,S1-WIRE-1,S1-WIRE-2,S1-A1,S1-A2,S1-A3,S1-A4,S1-A5,S1-A6,S1-A7,S1-A8,S1-1,S1-2,S1-7
IMPLEMENTED := $(IMPLEMENTED),$(STAGE1_BLOCK_A)
IMPLEMENTED := $(IMPLEMENTED),S1-DB-7,S1-DB-8,S1-DB-9,S1-DB-10,S1-DB-11,S1-PRO-,S1-WIRE-3
IMPLEMENTED := $(IMPLEMENTED),S1-SRV-,S1-GW-,S1-CMD-1,S1-CMD-2,S1-CMD-3,S1-CMD-4,S1-CMD-5,S1-CMD-6,S1-CMD-7,S1-CMD-9
IMPLEMENTED := $(IMPLEMENTED),S1-AGT-1,S1-AGT-2,S1-AGT-3,S1-AGT-4,S1-AGT-5,S1-AGT-6,S1-AGT-7,S1-AGT-8
IMPLEMENTED := $(IMPLEMENTED),S1-AGT-9,S1-AGT-10,S1-AGT-11,S1-AGT-12,S1-AGT-13,S1-AGT-14,S1-CMD-8
IMPLEMENTED := $(IMPLEMENTED),S1-AGT-15,S1-INS-,S1-WIRE-4,S1-WIRE-5
IMPLEMENTED := $(IMPLEMENTED),S2-DB-,S2-WIRE-2,S2-4
IMPLEMENTED := $(IMPLEMENTED),S2-EGR-1,S2-EGR-3,S2-EGR-4,S2-ARCH-1
IMPLEMENTED := $(IMPLEMENTED),S2-PRB-1,S2-PRB-2,S2-PRB-3,S2-PRB-4,S2-PRB-5,S2-PRB-6,S2-PRB-7
IMPLEMENTED := $(IMPLEMENTED),S2-SSL-0,S2-SSL-1,S2-SSL-2,S2-SSL-3,S2-SSL-5
IMPLEMENTED := $(IMPLEMENTED),S2-REV-2,S2-SM-,S2-WR-
IMPLEMENTED := $(IMPLEMENTED),S2-SCH-1,S2-SCH-2,S2-SCH-3,S2-SCH-4,S2-SCH-5,S2-REV-3,S2-RUN-2,S2-RUN-3,S2-HLT-1,S2-OBS-1
IMPLEMENTED := $(IMPLEMENTED),S2-VAL-1,S2-VAL-2,S2-VAL-3,S2-VAL-4,S2-VAL-6,S2-VAL-7,S2-LNK-,S2-API-3,S2-API-4,S2-API-14,S2-API-17,S2-MNT-4
IMPLEMENTED := $(IMPLEMENTED),S2-API-1,S2-API-6,S2-API-7,S2-API-8,S2-API-9,S2-API-10,S2-API-11,S2-UP-1,S2-UP-2,S2-UP-3,S2-DSH-,S2-RUN-1,S2-RUN-6
IMPLEMENTED := $(IMPLEMENTED),S2-MNT-1,S2-MNT-2,S2-MNT-3,S2-REV-1
IMPLEMENTED := $(IMPLEMENTED),S2-6,S2-A5,S2-A8,S2-ALR-,S2-WIRE-1,S2-SCH-7,S2-SSL-4,S2-SCH-9,S2-SCH-10
IMPLEMENTED := $(IMPLEMENTED),S2-EGR-,S2-TLS-,S2-PRB-8,S2-UP-4,S2-VAL-5,S2-RUN-4,S2-RUN-5,S2-SCH-6,S2-SCH-8,S2-API-,S2-MAT-1,S2-A4
IMPLEMENTED := $(IMPLEMENTED),S3-DB-0,S3-DB-1,S3-DB-2,S3-DB-3,S3-DB-4
REQUIRE_STORAGE ?= 1
ifeq ($(REQUIRE_STORAGE),1)
IMPLEMENTED := $(IMPLEMENTED),S3-DB-5
endif
IMPLEMENTED := $(IMPLEMENTED),S3-GW-1,S3-GW-2,S3-GW-3,S3-SRV-1,S3-SRV-2,S3-SRV-3,S3-AMD-1,S3-AMD-2,S3-ENG-1
IMPLEMENTED := $(IMPLEMENTED),S3-COL-1,S3-COL-2,S3-COL-3,S3-COL-4,S3-COL-5,S3-COL-6,S3-COL-7,S3-COL-8,S3-COL-9,S3-ARCH-1
IMPLEMENTED := $(IMPLEMENTED),S3-DOC-1,S3-DOC-2,S3-DOC-3,S3-DOC-4,S3-DOC-5
IMPLEMENTED := $(IMPLEMENTED),S3-AGM-1,S3-AGM-2,S3-AGM-3,S3-AGM-4,S3-AGM-5,S3-AGM-6,S3-AGM-7,S3-AGM-8
IMPLEMENTED := $(IMPLEMENTED),S3-ING-1,S3-ING-2,S3-ING-3,S3-ING-4,S3-ING-7,S3-ING-8,S3-ING-9,S3-ING-10,S3-MSG-1,S3-MSG-2,S3-MSG-3,S3-MSG-4,S3-ROL-4,S3-LAT-1,S3-LAT-2,S3-ST-1,S3-ST-2,S3-CFG-1,S3-CFG-2,S3-VAL-1
IMPLEMENTED := $(IMPLEMENTED),S3-ROL-1,S3-ROL-2,S3-ROL-3,S3-ROL-5,S3-ROL-6,S3-MNT-1,S3-MNT-2,S3-MNT-3,S3-MNT-4,S3-MNT-5,S3-HLT-1,S3-DB-6
IMPLEMENTED := $(IMPLEMENTED),S3-ST-3,S3-ST-4,S3-ST-5,S3-ST-6,S3-ST-7,S3-ING-6,S3-ALR-2,S3-ALR-3
IMPLEMENTED := $(IMPLEMENTED),S3-THR-1,S3-THR-2,S3-THR-3,S3-THR-4,S3-THR-5,S3-THR-6,S3-THR-7,S3-CTR-1,S3-CTR-2,S3-CTR-3,S3-CTR-4,S3-CTR-5,S3-CTR-6,S3-ALR-1,S3-ING-5,S3-ING-11
IMPLEMENTED := $(IMPLEMENTED),S3-API-1,S3-API-2,S3-API-3,S3-API-4,S3-API-5,S3-API-6,S3-API-7,S3-API-8,S3-API-9,S3-API-10,S3-CFG-3,S3-DSH-1,S3-OBS-1,S3-MAT-1,S3-WIRE-1,S3-WIRE-2,S3-4
IMPLEMENTED := $(IMPLEMENTED),S3-A1,S3-A2,S3-A3,S3-A4,S3-A5,S3-A6,S3-A7,S3-A8,S3-3,S3-5,S3-6,S3-1,S3-2,S3-7,S3-8,S3-MNT-6,S3-REL-1,S3-MAN-1,S3-MAN-2
IMPLEMENTED := $(IMPLEMENTED),S4-DB-0,S4-DB-1,S4-DB-2,S4-DB-3,S4-DB-4,S4-DB-6
IMPLEMENTED := $(IMPLEMENTED),S4-HTTP-1,S4-HTTP-2
IMPLEMENTED := $(IMPLEMENTED),S4-ING-1,S4-ING-2,S4-ING-3,S4-ING-4,S4-ING-5,S4-ING-6,S4-ING-7,S4-ING-8,S4-STO-6,S4-API-1
IMPLEMENTED := $(IMPLEMENTED),S4-ENV-1,S4-ENV-2,S4-ENV-3,S4-ENV-4,S4-ENV-5,S4-ENV-6,S4-ENV-7,S4-ING-9,S4-2
IMPLEMENTED := $(IMPLEMENTED),S4-NRM-1,S4-NRM-2,S4-NRM-3,S4-NRM-4,S4-NRM-5,S4-NRM-6,S4-NRM-7,S4-NRM-8,S4-SCR-1,S4-SCR-2,S4-SCR-3,S4-SCR-4,S4-SCR-5,S4-SCR-6,S4-SCR-7
IMPLEMENTED := $(IMPLEMENTED),S4-GRP-1,S4-GRP-2,S4-GRP-3,S4-GRP-4
IMPLEMENTED := $(IMPLEMENTED),S4-ING-10,S4-ING-11,S4-ISS-1,S4-ISS-2,S4-ISS-3,S4-ISS-4,S4-ISS-5,S4-ISS-6,S4-ISS-7
IMPLEMENTED := $(IMPLEMENTED),S4-STO-1,S4-STO-2,S4-STO-3,S4-STO-4,S4-STO-5,S4-STO-7,S4-3
IMPLEMENTED := $(IMPLEMENTED),S4-ALR-1,S4-ALR-2,S4-ALR-3,S4-ALR-4,S4-ALR-5,S4-ALR-6,S4-ALR-7
IMPLEMENTED := $(IMPLEMENTED),S4-MNT-1,S4-MNT-2,S4-MNT-3,S4-MNT-4,S4-MNT-5,S4-DB-5
IMPLEMENTED := $(IMPLEMENTED),S4-API-2,S4-API-3,S4-API-4,S4-API-5,S4-API-6,S4-API-7,S4-API-8,S4-API-9,S4-API-10,S4-API-11,S4-API-12,S4-API-13
IMPLEMENTED := $(IMPLEMENTED),S4-VAL-1,S4-VAL-2,S4-VAL-3,S4-VAL-4,S4-VAL-5,S4-MAT-1,S4-TST-1,S4-DSH-1,S4-OBS-1,S4-WIRE-1,S4-WIRE-2,S4-6
IMPLEMENTED := $(IMPLEMENTED),S4-A1,S4-A2,S4-A3,S4-A4,S4-A5,S4-A6,S4-A7,S4-4,S4-5
IMPLEMENTED := $(IMPLEMENTED),S5-DB-0,S5-DB-1,S5-DB-2,S5-DB-3,S5-DB-4,S5-CFG-1,S5-INS-5
IMPLEMENTED := $(IMPLEMENTED),S5-GW-1,S5-GW-2,S5-GW-3,S5-GW-4,S5-CMD-1,S5-CMD-2,S5-HTTP-1,S5-HTTP-2,S5-API-9
IMPLEMENTED := $(IMPLEMENTED),S5-RST-1,S5-RST-2,S5-RST-3,S5-RST-4,S5-RST-6,S5-RST-8,S5-REPO-1
IMPLEMENTED := $(IMPLEMENTED),S5-RST-5,S5-POL-3,S5-POL-4,S5-POL-5,S5-POL-7,S5-POL-8,S5-BUD-1,S5-BUD-2,S5-BUD-3,S5-BUD-4,S5-BUD-5,S5-BUD-7,S5-ALR-1,S5-ALR-2,S5-2
IMPLEMENTED := $(IMPLEMENTED),S5-AUTH-1,S5-AUTH-2,S5-AUTH-3,S5-TOK-2,S5-TOK-3,S5-TOK-5,S5-REPO-2,S5-REPO-3,S5-REPO-4,S5-CLI-2,S5-CLI-3,S5-CLI-5
IMPLEMENTED := $(IMPLEMENTED),S5-CONF-1,S5-CONF-4,S5-DMP-1,S5-DMP-2,S5-DMP-3,S5-DMP-5,S5-DMP-7,S5-DCK-1
IMPLEMENTED := $(IMPLEMENTED),S5-CONF-3,S5-CONF-5,S5-AGT-1,S5-AGT-2,S5-AGT-3,S5-AGT-4,S5-AGT-5,S5-AGT-7,S5-AGT-8,S5-DMP-4,S5-DMP-6
IMPLEMENTED := $(IMPLEMENTED),S5-SET-1,S5-SET-3,S5-SET-4,S5-SET-5,S5-SET-6,S5-SET-7,S5-SET-8,S5-SET-9,S5-SET-10,S5-SET-11,S5-SET-12,S5-SET-13,S5-SET-14,S5-PWD-1,S5-PWD-2,S5-PWD-3,S5-PWD-4
IMPLEMENTED := $(IMPLEMENTED),S5-SRC-1,S5-SRC-2,S5-SRC-3,S5-SCH-1,S5-SCH-2,S5-SCH-3,S5-SCH-4,S5-SCH-5,S5-SCH-6,S5-SCH-7,S5-RES-1,S5-RES-2,S5-RES-3,S5-RES-4,S5-MAI-1,S5-MAI-2,S5-MAI-3,S5-POL-2,S5-RET-1,S5-RET-2,S5-RET-3,S5-RET-4,S5-RET-5,S5-7,S5-A3
IMPLEMENTED := $(IMPLEMENTED),S5-ALR-4,S5-ALR-5,S5-HK-1,S5-HK-2,S5-HK-3,S5-HK-4,S5-HK-5,S5-HK-6,S5-MAI-4,S5-MAI-5,S5-POL-6,S5-TOK-4
IMPLEMENTED := $(IMPLEMENTED),S5-API-1,S5-API-2,S5-API-3,S5-API-4,S5-API-5,S5-API-6,S5-API-7,S5-API-8,S5-API-10,S5-VAL-1,S5-VAL-2,S5-TOK-1,S5-MAT-1,S5-DSH-1,S5-OBS-1,S5-WIRE-1,S5-WIRE-2,S5-WIRE-3,S5-ALR-3,S5-DB-5
IMPLEMENTED := $(IMPLEMENTED),S5-INS-1,S5-INS-2,S5-INS-3,S5-INS-4
IMPLEMENTED := $(IMPLEMENTED),S5-A6,S5-6
# Tested only by acceptance-stage5, itest-backup, itest-s3 and itest-sftp (restic, Docker images, OpenSSH's
# sftp-server), which the CI job does not run.
REQUIRE_BACKUP ?= 1
ifeq ($(REQUIRE_BACKUP),1)
IMPLEMENTED := $(IMPLEMENTED),S5-A1,S5-A2,S5-A4,S5-PWD-5,S5-3,S5-5,S14-A1,S14-A2,S14-A3,S19-A1,S19-A2
endif
IMPLEMENTED := $(IMPLEMENTED),S5-CLI-1,S5-CLI-4
IMPLEMENTED := $(IMPLEMENTED),S5-CONF-2,S5-SET-2,S5-AGT-6,S5-A5,S5-4,S5-POL-1
IMPLEMENTED := $(IMPLEMENTED),S6-,S7-,S8-,S9-,S10-,S11-,S12-
# Stage 13 without S13-A1, which only the install test runs (make installtest).
IMPLEMENTED := $(IMPLEMENTED),S13-REL-,S13-RUN-,S13-DIR-,S13-ADR-,S13-ADM-,S13-INS-,S13-RE-
IMPLEMENTED := $(IMPLEMENTED),S14-S3-,S14-CFG-,S14-HUB-,S14-STO-,S14-LCK-,S14-MOV-,S14-TGT-,S14-SHR-,S14-MIG-,S14-API-,S14-ALR-
IMPLEMENTED := $(IMPLEMENTED),S15-
IMPLEMENTED := $(IMPLEMENTED),S16-
IMPLEMENTED := $(IMPLEMENTED),S18-
IMPLEMENTED := $(IMPLEMENTED),S20-
IMPLEMENTED := $(IMPLEMENTED),S21-
IMPLEMENTED := $(IMPLEMENTED),S22-
IMPLEMENTED := $(IMPLEMENTED),S23-
IMPLEMENTED := $(IMPLEMENTED),S24-
IMPLEMENTED := $(IMPLEMENTED),S25-
IMPLEMENTED := $(IMPLEMENTED),S19-SSH-,S19-CON-,S19-STO-,S19-TGT-,S19-SPC-,S19-MIG-,S19-API-
PREFIX ?=
VERIFYING ?= 0
TAGGED_RESULTS = $(sort $(wildcard dist/test-*.json))
TRACE_RESULTS = dist/test.json$(foreach result,$(TAGGED_RESULTS),$(comma)$(result))
comma := ,
empty :=
space := $(empty) $(empty)
TRACE_FLAGS = $(if $(filter 1,$(RELEASE)),-release) $(if $(PREFIX),-prefix '$(PREFIX)',$(if $(filter-out 1,$(VERIFYING)),-required '$(IMPLEMENTED)',-required '$(VERIFY_REQUIRED)'))
# Stages whose every untagged ID `make verify` enforces; a stage under construction is enforced through IMPLEMENTED.
VERIFY_REQUIRED := S0-,S1-,S2-,S3-,S4-,S6-,S13-,$(IMPLEMENTED)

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
SUITE = rm -rf '$(TEST_DATABASES)' && mkdir -p '$(TEST_DATABASES)' && WATCHET_TEST_DATABASES='$(TEST_DATABASES)' $(GO) test -p $(TEST_P) $(if $(filter-out 0,$(RACE)),-race) -timeout 20m -shuffle=on -count=1 -coverpkg=./internal/... -json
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
	@WATCHET_INSTALLTEST=1 bash -o pipefail -c '$(GO) test -json -count=1 $(if $(filter-out 0,$(RACE)),-race) -tags installtest,itest ./test/install | tee dist/test-installtest.json'

.PHONY: build-agenttest-agent build-agenttest-hub
build-agenttest-agent:
	mkdir -p dist
	CGO_ENABLED=0 $(GO) build -tags agenttest -trimpath -ldflags '$(LDFLAGS)' -o dist/watchet-agent-test ./cmd/agent

build-agenttest-hub:
	mkdir -p dist
	CGO_ENABLED=0 $(GO) build -tags agenttest -trimpath -ldflags '$(LDFLAGS)' -o dist/watchet-agenttest ./cmd/hub

itest: build build-failmigration build-alerttest-hub build-agenttest-agent build-agenttest-hub build-sitestest-hub
	$(call tagged_test,itest,./test/acceptance,$(ITEST_FLAGS))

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

tagged_test = @bash -o pipefail -c '$(GO) test -json -shuffle=on -count=1 $(if $(filter-out 0,$(RACE)),-race) -tags $(1) $(2) $(3) | tee dist/test-$(or $(4),$(1)).json'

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
