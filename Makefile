# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

GO ?= go
BUF ?= buf
GOLANGCI_LINT ?= golangci-lint
# Pinned, so `go run` fetches the same version everywhere. Floors live in .testcoverage.yml.
GO_TEST_COVERAGE ?= go run github.com/vladopajic/go-test-coverage/v2@v2.23.0
GAPS ?= 30
.DEFAULT_GOAL := test
APP_BINARIES := robotelos robotelos-control-plane robotelos-data-plane robotelos-fleet-agent robotelos-operator robotelos-mcp-server robotelos-arc robotelos-chat robotelos-mcpmock robotelos-participation robotelos-ims-as
# robotelos-ims-as has no container image yet (docs/architecture/design-ims-application-server.md, section 6). robotelos-participation has
# none either: nothing deploys it yet (robotelos/robotelos#532).
IMAGE_BINARIES := $(filter-out robotelos-participation robotelos-ims-as,$(APP_BINARIES))
DIST_DIR ?= dist
IMAGE_PREFIX ?= robotelos
IMAGE_TAG ?= dev
ifeq ($(OS),Windows_NT)
EXE := .exe
endif

# The version of a build: one program computes it from git (scripts/buildversion, ADR 0037 decisions 13 and 14).
# BUILDVERSION_OUT is computed on first use and never again in the same make run, so git is called once, and
# not at all by a target that does not use VERSION, COMMIT, TREE_STATE, DATE or LDFLAGS. The status of the
# program is checked right after $(shell): a make without .SHELLSTATUS (before 4.2) stops here instead of
# building with an empty version. The program prints its own message on stderr, which $(shell) does not capture.
BUILDVERSION ?= $(GO) run ./scripts/buildversion
BUILDVERSION_OUT = $(eval BUILDVERSION_OUT := $(shell $(BUILDVERSION) --format make)$(if $(filter 0,$(.SHELLSTATUS)),,$(error the version computation failed (the message of the program is above, if it printed one), or this make is older than 4.2 and has no .SHELLSTATUS: install GNU Make 4.2 or newer)))$(BUILDVERSION_OUT)
buildversion_get = $(patsubst $(1)=%,%,$(filter $(1)=%,$(BUILDVERSION_OUT)))
comma := ,
VERSION = $(call buildversion_get,VERSION)
COMMIT = $(call buildversion_get,COMMIT)
TREE_STATE = $(call buildversion_get,TREE_STATE)
DATE = $(call buildversion_get,DATE)
IMAGE_TAGS = $(subst $(comma), ,$(call buildversion_get,IMAGE_TAGS))
CHART_VERSION = $(call buildversion_get,CHART_VERSION)
CHART_OCI_TAG = $(call buildversion_get,CHART_OCI_TAG)
IS_STABLE = $(call buildversion_get,IS_STABLE)
IS_PUBLISHABLE = $(call buildversion_get,IS_PUBLISHABLE)
VERSION_PKG := github.com/robotelos/robotelos/internal/version
LDFLAGS = -X $(VERSION_PKG).Version=$(VERSION) -X $(VERSION_PKG).Commit=$(COMMIT) -X $(VERSION_PKG).TreeState=$(TREE_STATE) -X $(VERSION_PKG).Date=$(DATE)

.PHONY: version binaries images $(addprefix binary-,$(APP_BINARIES)) $(addprefix image-,$(IMAGE_BINARIES))
# Prints what the binaries are stamped with. IMAGE_TAGS and CHART_VERSION are empty for a dirty tree.
version:
	@echo "VERSION=$(VERSION)"
	@echo "COMMIT=$(COMMIT)"
	@echo "TREE_STATE=$(TREE_STATE)"
	@echo "DATE=$(DATE)"
	@echo "IMAGE_TAGS=$(IMAGE_TAGS)"
	@echo "CHART_VERSION=$(CHART_VERSION)"
	@echo "CHART_OCI_TAG=$(CHART_OCI_TAG)"
	@echo "IS_STABLE=$(IS_STABLE)"
	@echo "IS_PUBLISHABLE=$(IS_PUBLISHABLE)"
binaries: $(addprefix binary-,$(APP_BINARIES))
images: $(addprefix image-,$(IMAGE_BINARIES))

$(addprefix binary-,$(APP_BINARIES)): binary-%:
	$(GO) build -mod=readonly -trimpath -ldflags "$(LDFLAGS)" -o "$(DIST_DIR)/$*$(EXE)" ./cmd/$*

$(addprefix image-,$(IMAGE_BINARIES)): image-%:
	docker build --build-arg APP=$* --tag "$(IMAGE_PREFIX)/$*:$(IMAGE_TAG)" --file deploy/app/Dockerfile .

# A local release build with nothing pushed (ADR 0037, plan R3.8): `goreleaser release --snapshot --clean` with the
# values of scripts/buildversion, then scripts/release-verify.sh. IMAGE_TAG_1 to IMAGE_TAG_4 are the four words of
# IMAGE_TAGS and are always set (empty when unused; GoReleaser drops an empty tag). On a dirty tree IMAGE_TAGS is
# empty (ADR 0037, decision 14), and only this target gives IMAGE_TAG_1 a local fallback: VERSION with + as -.
# Without syft on PATH the SBOMs are skipped. Without goreleaser on PATH the pinned version is run with go run.
# Needs Docker and bash (git bash on Windows).
GORELEASER_VERSION ?= v2.20.3
# The environment GoReleaser reads (.goreleaser.yaml), shared by release-snapshot and release-check.
RELEASE_ENV = export VERSION='$(VERSION)' COMMIT='$(COMMIT)' TREE_STATE='$(TREE_STATE)' DATE='$(DATE)' IMAGE_TAG_1='$(if $(strip $(IMAGE_TAGS)),$(word 1,$(IMAGE_TAGS)),$(subst +,-,$(VERSION)))' IMAGE_TAG_2='$(word 2,$(IMAGE_TAGS))' IMAGE_TAG_3='$(word 3,$(IMAGE_TAGS))' IMAGE_TAG_4='$(word 4,$(IMAGE_TAGS))'
# Prints the values of RELEASE_ENV, one NAME=value line each; scripts/release-env_test.sh compares them with
# `scripts/release-env.sh snapshot`, which gives the same values by the same mapping (plan R5.0).
.PHONY: release-env-print
release-env-print:
	@set -e; \
	$(RELEASE_ENV); \
	printf '%s=%s\n' VERSION "$$VERSION" COMMIT "$$COMMIT" TREE_STATE "$$TREE_STATE" DATE "$$DATE" IMAGE_TAG_1 "$$IMAGE_TAG_1" IMAGE_TAG_2 "$$IMAGE_TAG_2" IMAGE_TAG_3 "$$IMAGE_TAG_3" IMAGE_TAG_4 "$$IMAGE_TAG_4"

# The tests of the release scripts (scripts/release-env.sh, scripts/release-preflight.sh). Needs bash, git, go and make.
.PHONY: release-scripts-test
release-scripts-test:
	bash scripts/release-env_test.sh
	bash scripts/release-preflight_test.sh
	bash scripts/release-digests_test.sh
	bash scripts/release-check-environment_test.sh
	bash scripts/release-delete-draft_test.sh
	bash scripts/release-sbom_test.sh
	bash scripts/release-smoke_test.sh
	bash scripts/release-promote_test.sh
	bash scripts/release-charts_test.sh
	bash scripts/snapshot-publish_test.sh
	bash scripts/snapshot-charts_test.sh
	bash scripts/chart-registry-check_test.sh
	bash scripts/snapshot-smoke_test.sh
	bash scripts/snapshot-release_test.sh
	bash scripts/snapshot-release-verify_test.sh
	bash scripts/install_test.sh
	bash scripts/k8s-install_test.sh

# The test of the pull request issue-link check (scripts/check-pr-issue-link.sh). Needs bash.
.PHONY: pr-issue-link-test
pr-issue-link-test:
	bash scripts/check-pr-issue-link_test.sh

# The test of the path gate of the CI job release-build (scripts/release-gate.sh, plan R3.7). Needs bash.
.PHONY: release-gate-test
release-gate-test:
	bash scripts/release-gate_test.sh

# The test of the SessionStart base check of .claude/settings.json (scripts/session-base-check.sh, issue #504).
# Needs bash, git and python3 or node.
.PHONY: session-base-check-test
session-base-check-test:
	bash scripts/session-base-check_test.sh

# Cross-builds every main package of .goreleaser.yaml for every system and architecture and discards the result
# (CI job release-crossbuild).
.PHONY: release-crossbuild
release-crossbuild:
	bash scripts/release-crossbuild.sh


# `goreleaser check` of .goreleaser.yaml with the same environment (plan R3.7). It can fail in a clone without a git remote.
.PHONY: release-check
release-check:
	@set -e; \
	$(RELEASE_ENV); \
	if command -v goreleaser >/dev/null 2>&1; then \
		goreleaser check; \
	else \
		$(GO) run github.com/goreleaser/goreleaser/v2@$(GORELEASER_VERSION) check; \
	fi

.PHONY: release-snapshot
release-snapshot:
	@set -e; \
	$(RELEASE_ENV); \
	echo "release-snapshot: VERSION=$$VERSION image tags: '$$IMAGE_TAG_1' '$$IMAGE_TAG_2' '$$IMAGE_TAG_3' '$$IMAGE_TAG_4'"; \
	skip=""; sbom=1; \
	if ! command -v syft >/dev/null 2>&1; then echo "release-snapshot: syft is not on PATH, skipping the SBOMs"; skip="--skip=sbom"; sbom=0; fi; \
	if command -v goreleaser >/dev/null 2>&1; then \
		goreleaser release --snapshot --clean $$skip; \
	else \
		$(GO) run github.com/goreleaser/goreleaser/v2@$(GORELEASER_VERSION) release --snapshot --clean $$skip; \
	fi; \
	RELEASE_REQUIRE_SBOM=$$sbom bash scripts/release-verify.sh

# On Windows Testcontainers does not find Docker reliably without being told: with DOCKER_HOST unset it falls back to a
# search whose only Windows candidate is a rootless-socket lookup that always fails, and it reports that failure
# ("rootless Docker is not supported on Windows") when many test packages start at once. The named pipe of Docker
# Desktop is the one address there, so it is set unless the environment already names one.
ifeq ($(OS),Windows_NT)
export DOCKER_HOST ?= npipe:////./pipe/docker_engine
endif

.PHONY: openapi3 openapi-check sdk-ts-check sdk-contract test test-integration test-k8s-envtest test-k8s-e2e test-k8s-chaos k8s-chaos-up k8s-e2e-up k8s-e2e-down k8s-install-up k8s-install-verify k8s-install-down test-k8s-install helm-check test-load test-soak demo-control-plane test-telemetry test-telemetry-participation test-substrate-e2e vet lint coverage coverage-tests coverage-gate coverage-shard-test coverage-gaps build generate generate-check check fmt-check docs docs-lint docs-deps docs-serve docs-preview test-faults test-race-control test-fuzz-control

# The root module includes headless console and voice tests. Native media and
# the desktop entry point have their own build tags.
test:
	$(GO) test ./...

# Integration tests are opt-in because they require Docker or a configured
# external PostgreSQL instance. ROBOTELOS_TEST_DATABASE_URL overrides Testcontainers.
test-integration:
	$(GO) test -tags=integration -count=1 -timeout 40m ./runtime/internal/migrate ./runtime/app/migratecmd ./runtime/internal/suites/migraterace ./runtime/dataplane/gateway ./runtime/dataplane ./runtime/controlplane/internal/server ./runtime/internal/persistence/postgres ./runtime/dataplane/conversations/postgres ./runtime/dataplane/participationstore ./runtime/participation ./runtime/participation/participationmetrics ./runtime/participation/participationapp ./runtime/controlplane/accounts ./runtime/controlplane/agents ./runtime/controlplane/deploy ./runtime/controlplane/fleets ./runtime/controlplane/fleetsync ./runtime/controlplane/app ./runtime/controlplane/internal/fleetevents ./runtime/controlplane/internal/reconcile ./runtime/controlplane/platformapi ./runtime/controlplane/models ./runtime/controlplane/internal/prompts ./runtime/controlplane/internal/skills ./runtime/controlplane/internal/mcpservers ./runtime/controlplane/testfixtures ./runtime/controlplane/internal/channels ./runtime/controlplane/internal/voicecatalog ./runtime/controlplane/internal/secretintake ./runtime/controlplane/internal/intakegrants ./runtime/controlplane/internal/secrets ./runtime/internal/testsupport/platformtest ./runtime/controlplane/internal/e2e ./runtime/dataplane/internal/releasestore ./runtime/dataplane/internal/split ./runtime/dataplane/mcpconn ./runtime/internal/domain/selector ./cli ./runtime/internal/suites/pgtap ./runtime/internal/obs ./runtime/dataplane/fleetsecrets ./runtime/internal/mcpmock/pgfixtures ./runtime/dataplane/internal/intake ./runtime/dataplane/usagestore ./runtime/controlplane/usage ./runtime/controlplane/usage/worker -v

# Kubernetes tests of the control plane, in two layers (see operator/README.md).
# envtest: a real kube-apiserver and etcd, no nodes, no pods. Downloads the binaries once.
# Install Robotelos with its two Helm charts on two kind clusters (control plane and prod data plane) and check it.
# See deploy/helm/README.md. Needs Docker, kind, kubectl, helm and go, and the images from `make release-snapshot`.
# Lint and validate the Helm charts and check the separation of the namespaces; no cluster needed.
helm-check:
	scripts/helm-check.sh

k8s-install-up:
	scripts/k8s-install.sh up

k8s-install-verify:
	scripts/k8s-install.sh verify

k8s-install-down:
	scripts/k8s-install.sh down

# Tests against the installation: the Go checks (namespaces, fleets, a rollout reaching the fleet) and the browser
# sign-in. Run make k8s-install-up first.
test-k8s-install:
	scripts/helm-check.sh
	scripts/k8s-install.sh verify
	ROBOTELOS_INSTALL_UI=http://127.0.0.1:3100 $(GO) test -tags 'integration k8sinstall' -count=1 -timeout 30m -run TestInstall -v ./runtime/controlplane/internal/e2e
	cd ui && ROBOTELOS_INSTALL_UI=http://127.0.0.1:3100 pnpm exec playwright test --project=install

test-k8s-envtest:
	cd operator && KUBEBUILDER_ASSETS="$$($(GO) run sigs.k8s.io/controller-runtime/tools/setup-envtest@latest use -p path)" $(GO) test -tags envtest -count=1 ./envtest

# kind: two clusters, robotelos-nonprod (dev and stg) and robotelos-prod (prod), each with the real
# operator. The control plane (real PostgreSQL), the fleet agents and the data databases run on
# the host. Needs Docker, kind and kubectl. Creates the clusters on first use and leaves them
# running; remove them with `make k8s-e2e-down`. Only kind contexts are accepted.
k8s-e2e-up:
	scripts/k8s-e2e.sh up

k8s-e2e-down:
	scripts/k8s-e2e.sh down

test-k8s-e2e: k8s-e2e-up
	ROBOTELOS_K8S_CONTEXT=kind-robotelos-nonprod ROBOTELOS_K8S_CONTEXT_NONPROD=kind-robotelos-nonprod ROBOTELOS_K8S_CONTEXT_PROD=kind-robotelos-prod $(GO) test -tags 'integration k8se2e' -count=1 -timeout 20m -run TestKind -v ./runtime/controlplane/internal/e2e

# Chaos Mesh in the nonprod kind cluster (needs helm). The chaos test runs the fleet agent as a pod in that
# cluster and has Chaos Mesh cut, slow and kill what lies between it and the control plane on the host.
k8s-chaos-up: k8s-e2e-up
	scripts/k8s-e2e.sh chaos

test-k8s-chaos: k8s-chaos-up
	ROBOTELOS_CHAOS=1 ROBOTELOS_K8S_CONTEXT_NONPROD=kind-robotelos-nonprod ROBOTELOS_K8S_CONTEXT_PROD=kind-robotelos-prod $(GO) test -tags 'integration k8se2e' -count=1 -timeout 30m -run TestChaos -v ./runtime/controlplane/internal/e2e

# Load tests of the control plane, against real PostgreSQL: idle fleets waiting by polling and by notification,
# and many concurrent clients on the Platform API endpoints. The numbers are logged (-v).
test-load:
	ROBOTELOS_LOAD=1 $(GO) test -tags integration -count=1 -timeout 20m -run 'TestLoad' -v ./runtime/controlplane/internal/e2e

# Soak: the Platform API under a moderate load for ROBOTELOS_SOAK_SECONDS (default 40) while database connections are
# killed and the API server is restarted; checks recovery, consistency, leaks and drift.
test-soak:
	ROBOTELOS_SOAK=1 $(GO) test -tags integration -count=1 -timeout 30m -run 'TestStability' -v ./runtime/controlplane/internal/e2e

# Serves a real control plane (PostgreSQL in a container, reconciler, fleet agents, Platform API)
# with seeded demo data for the management view of the console (apps/console). It prints one
# ROBOTELOS_DEMO_READY line with the address, account id and test tokens, and runs until Ctrl+C.
demo-control-plane:
	ROBOTELOS_DEMO=1 $(GO) test -tags integration -run '^TestServeDemoControlPlane$$' -timeout 0 -count=1 -v ./runtime/controlplane/internal/e2e

# Fault-injection tests (docs/architecture/fault-injection-strategy.md): proxy faults, killed and
# frozen worker processes, lost commits, database-side faults. Needs Docker or Podman. Failed
# tests keep their evidence (seed, journal, turns) under FAULT_ARTIFACTS. COUNT repeats each test.
FAULT_ARTIFACTS ?= fault-artifacts
COUNT ?= 1
test-faults:
	mkdir -p $(FAULT_ARTIFACTS)
	$(GO) test -race -count=$(COUNT) ./faultkit/... ./protocol/e2e ./protocol/server/memstore
	$(GO) test -tags=integration -race -count=$(COUNT) -timeout 30m -artifacts -outputdir=$(FAULT_ARTIFACTS) \
		-run 'Chaos|Crash|Concurrent|Sigkilled|Frozen|CommitLost|FailedCommit|TerminatedBackends|FaultScenarios' ./runtime/dataplane/conversations/postgres
	$(GO) test -tags=integration -race -count=$(COUNT) -timeout 30m -artifacts -outputdir=$(FAULT_ARTIFACTS) \
		-run 'TestEngine|TestIdleEngine|TestTwoEngines|TestDecisionOnSuperseded|TestLostAcknowledgementOf|TestRefusedCommitOfTheIntent' ./runtime/internal/suites/scenarios
	$(GO) test -tags=integration -race -count=$(COUNT) -timeout 30m -artifacts -outputdir=$(FAULT_ARTIFACTS) ./runtime/dataplane/participationstore ./runtime/participation ./runtime/participation/participationapp

# The services of the web slices under the race detector, with their integration tests on PostgreSQL: the concurrent
# updates, creates, copies and deletes, and the one-time links. Needs Docker or Podman.
test-race-control:
	$(GO) test -tags=integration -race -count=$(COUNT) -timeout 30m ./runtime/controlplane/agents ./runtime/controlplane/models ./runtime/controlplane/internal/prompts \
		./runtime/controlplane/internal/skills ./runtime/controlplane/internal/mcpservers ./runtime/controlplane/internal/secretintake \
		./runtime/controlplane/internal/secretstore ./runtime/controlplane/platformapi ./runtime/controlplane/releases \
		./runtime/controlplane/apiserver ./runtime/controlplane/core/page ./mcpserver/mcpapi ./runtime/controlplane/internal/promptcontract \
		./runtime/controlplane/deploy ./runtime/controlplane/internal/reconcile ./runtime/controlplane/fleetsync ./runtime/controlplane/accounts \
		./runtime/controlplane/internal/channels ./runtime/controlplane/testfixtures ./runtime/controlplane/internal/voicecatalog ./runtime/controlplane/internal/platformadmin \
		./runtime/controlplane/fleets ./runtime/internal/domain/selector ./runtime/controlplane/internal/platformtest/oracle \
		./runtime/controlplane/billing ./runtime/controlplane/usage ./metering/...

# Fuzzing. Go fuzzes exactly one target per package per run, so every target is one entry of FUZZ_TARGETS:
#   moduleDir:pkg:Name[:tag]
# moduleDir is the directory of the Go module (. or operator), pkg the package below it, tag the one build tag
# of the file that holds the target. internal/architecture/fuzz_registry_test.go requires that every Fuzz
# function of the root module is listed here, with its tag, and that no entry names a missing function.
#   make test-fuzz-short    every target for FUZZTIME each (default 10s; about 10 minutes in all)
#   make test-fuzz-long     every target for FUZZTIME_LONG each (default 5m; about 3 hours in all)
#   make test-fuzz-control  the Control API targets (runtime/controlplane and the selector); make fuzz: the protocol
# A failure leaves its input under <pkg>/testdata/fuzz/<Name>/ of the package: commit it with the fix.
# A target with a build tag needs what the tag needs: the tag integration starts PostgreSQL through
# Testcontainers (Docker or Podman). FUZZ_SKIP_TAGS lists tags whose targets are skipped, with a printed note,
# for a machine without a container engine: make test-fuzz-short FUZZ_SKIP_TAGS=integration
# The recipes are POSIX sh. On Windows, make needs sh (Git Bash) on PATH.
FUZZTIME ?= 10s
FUZZTIME_LONG ?= 5m
FUZZ_SKIP_TAGS ?=
FUZZ_TARGETS = \
	.:protocol:FuzzCommandDigestIgnoresFormatting \
	.:protocol/server:FuzzSessionMessages \
	.:protocol/client:FuzzClientDecodesServerMessages \
	.:protocol/e2e:FuzzSubmitMessageContent \
	.:runtime/controlplane/models:FuzzCheckCredential \
	.:runtime/controlplane/models:FuzzCheckCredentialAcceptsOnlyWhatItsStrategyMeans \
	.:runtime/controlplane/models:FuzzNormalize \
	.:runtime/controlplane/internal/prompts:FuzzFingerprints \
	.:runtime/controlplane/internal/prompts:FuzzCheckContract \
	.:runtime/controlplane/internal/promptcontract:FuzzCheck \
	.:runtime/controlplane/internal/skills:FuzzNormalizeAndFingerprints \
	.:runtime/controlplane/agents:FuzzValidName \
	.:runtime/controlplane/agents:FuzzCheckMetadata \
	.:runtime/controlplane/agents:FuzzSpecValidate \
	.:runtime/controlplane/agents:FuzzSamePins \
	.:runtime/controlplane/agents:FuzzSameSpec \
	.:runtime/controlplane/apiserver:FuzzGatewayREST \
	.:metering:FuzzPlanValidate \
	.:runtime/controlplane/internal/mcpservers:FuzzNormalize \
	.:runtime/controlplane/internal/mcpservers:FuzzBindingSpec \
	.:runtime/controlplane/internal/mcpservers:FuzzCheckCredential \
	.:runtime/controlplane/internal/mcpservers:FuzzAuthHeaders \
	.:runtime/controlplane/internal/secretstore:FuzzValidRef \
	.:runtime/controlplane/internal/secretstore:FuzzPutGet \
	.:runtime/controlplane/core/page:FuzzBeginNeverPanicsAndRefusesWithAnInvalidArgument \
	.:ims/internal/isc:FuzzHandlePacket \
	.:voice/softphone:FuzzReadReginfo \
	.:voice/softphone:FuzzReadStun \
	.:client/promptpatch:FuzzMerge \
	.:client/skillpatch:FuzzMerge \
	.:runtime/controlplane/internal/entityname:FuzzDuplicate \
	.:evalkit/personas:FuzzApply \
	.:runtime/controlplane/releases:FuzzCompile \
	.:runtime/controlplane/releases:FuzzCompileSchema3 \
	.:runtime/controlplane/releases:FuzzVerify \
	.:runtime/internal/domain/selector:FuzzSelectorSQLMatchesItsArguments \
	.:runtime/controlplane/internal/e2e:FuzzAgentNameRuleMatchesTheDatabase:integration \
	.:runtime/controlplane/internal/accountapi:FuzzUpdatePersonalAccountRequest \
	.:runtime/controlplane/internal/accountapi:FuzzDeletePersonalAccountRequest \
	.:fleet:FuzzDirRuntimeKeysStayInsideTheDirectory \
	.:fleet:FuzzIDFromCertificateNeverNamesAFleetItCannotRebuild \
	.:platform:FuzzCompareAnswersConsistently \
	.:operator/projector:FuzzSpecFromPool \
	.:voice/rtp/jitter:FuzzBuffer \
	.:voice/rtp/rtcp:FuzzParse
# $(call fuzz-run,entries,fuzztime): one `go test -fuzz` per entry; stops at the first failure.
define fuzz-run
@set -e; for t in $(1); do \
	mod=$${t%%:*}; rest=$${t#*:}; pkg=$${rest%%:*}; rest=$${rest#*:}; name=$${rest%%:*}; tag=""; \
	case "$$rest" in *:*) tag=$${rest#*:};; esac; \
	skip=""; \
	if [ -n "$$tag" ]; then for s in $(FUZZ_SKIP_TAGS); do if [ "$$s" = "$$tag" ]; then skip=1; fi; done; fi; \
	if [ -n "$$skip" ]; then echo "== SKIPPED $$mod $$pkg $$name (tag $$tag is in FUZZ_SKIP_TAGS)"; continue; fi; \
	echo "== $$mod $$pkg $$name $$tag"; \
	if [ -n "$$tag" ]; then \
		$(GO) -C "$$mod" test -tags="$$tag" -run '^$$' -fuzz "^$$name$$" -fuzztime $(2) "./$$pkg"; \
	else \
		$(GO) -C "$$mod" test -run '^$$' -fuzz "^$$name$$" -fuzztime $(2) "./$$pkg"; \
	fi; \
done
endef
.PHONY: test-fuzz-short test-fuzz-long fuzz
test-fuzz-short:
	$(call fuzz-run,$(FUZZ_TARGETS),$(FUZZTIME))
test-fuzz-long:
	$(call fuzz-run,$(FUZZ_TARGETS),$(FUZZTIME_LONG))
# The Control API targets (28): the selector target and the integration-tagged cp/e2e target are in it, so without Docker run
# `make test-fuzz-control FUZZ_SKIP_TAGS=integration`.
test-fuzz-control:
	$(call fuzz-run,$(filter .:runtime/controlplane/% .:runtime/internal/domain/selector:%,$(FUZZ_TARGETS)),$(FUZZTIME))
# The fuzz targets of the protocol, FUZZTIME each.
fuzz:
	$(call fuzz-run,$(filter .:protocol%,$(FUZZ_TARGETS)),$(FUZZTIME))

# Starts the gateway on PostgreSQL with telemetry on and checks that traces,
# metrics and logs arrive in a Grafana stack (grafana/otel-lgtm, about 1 GB, takes
# a minute). Needs Docker or Podman. Opt-in: it is slow and pulls a large image.
test-telemetry:
	$(GO) test -tags="integration telemetry" -count=1 -timeout 15m ./runtime/dataplane/gateway -run '^TestTelemetryReachesGrafana$$' -v

# Starts the process robotelos-participation on PostgreSQL with a fake media server
# and checks its dashboard and its alert rules in the same image. Opt-in as well.
test-telemetry-participation:
	$(GO) test -tags="integration telemetry" -count=1 -timeout 15m ./runtime/participation/participationapp -run '^TestTheDashboardAndTheAlarmsAnswerOnARealStack$$' -v

# Requires a live Substrate cluster, a robotelos-harness ActorTemplate, API
# credentials, and ingress mTLS credentials. See features/local-development.md.
test-substrate-e2e:
	$(GO) test -tags=integration -count=1 ./runtime/dataplane -run '^TestSubstrateExecutionEndToEnd$$' -v

vet:
	$(GO) vet ./...
	$(GO) vet -tags devtools ./...
	GOOS=linux CGO_ENABLED=0 $(GO) vet -tags imslab ./ims/lab/...
	$(GO) vet -tags devupjourney ./cli/journey/...

# golangci-lint runs the standard linters (which include the vet analyzers) plus
# the settings in .golangci.yml. Install it as described in the repository docs.
lint:
	$(GOLANGCI_LINT) run ./...

build:
	$(GO) build ./...
	$(GO) build -tags devtools ./...

# Go code from every proto, then the Swagger 2.0 file of the Control API (needs protoc-gen-openapiv2 on PATH,
# see docs/architecture/typescript-control-api-sdk.md). Neither step needs Node.
generate:
	cd api/proto && $(BUF) generate
	cd api/proto && $(BUF) generate --template buf.gen.openapi.yaml

# Converts api/openapi/controlplane.swagger.json to OpenAPI 3.0 (api/openapi/controlplane.v1.json). Needs Node 20
# and npm; not part of make check. Run it after make generate when a controlplane proto changed.
openapi3:
	cd api/openapi && npm ci --ignore-scripts && node convert.mjs

# Regenerates the OpenAPI 3.0 file and fails when it differs from the committed one. Needs Node.
openapi-check: openapi3
	git diff --exit-code -- api/openapi

# The TypeScript client (sdk/control-api-ts): install from the lockfile, typecheck, test, build, and check the
# generated schema against api/openapi/controlplane.v1.json. Needs Node 20 and pnpm; not part of make check.
sdk-ts-check:
	cd sdk/control-api-ts && pnpm install --frozen-lockfile && pnpm typecheck && pnpm test && pnpm build && pnpm generate:check

# The contract test of the TypeScript client against the real Control API (PostgreSQL, Keycloak and the control
# plane, each of its own; see scripts/sdk-contract.ps1). Needs Docker, Go, Node 20, pnpm and PowerShell 7.
sdk-contract:
	pwsh -NoProfile -File scripts/sdk-contract.ps1

generate-check:
	cd api/proto && $(BUF) lint && $(BUF) generate && $(BUF) generate --template buf.gen.openapi.yaml
	git diff --exit-code -- api/robotelos api/openapi

# Lists the tracked Go files that gofmt -s would change. Tracked files only, so dot-directories such as .worktrees and
# .cache-go are skipped; CI's `gofmt -s -l .` also sees untracked files. Fails on gofmt's own errors (exit 2) too.
fmt-check:
	@out=$$(git ls-files -z '*.go' | xargs -0 gofmt -s -l) || exit 1; if [ -n "$$out" ]; then echo "$$out"; echo "gofmt -s: the files above need formatting"; exit 1; fi

check: fmt-check generate-check build coverage vet lint

# Turns on the shared git hooks (.githooks) for this clone: formatting, SPDX headers and a secret scan
# before a commit; build, vet and lint before a push. Git never installs hooks on clone.
.PHONY: hooks
hooks:
	sh scripts/install-hooks.sh

# Unit tests and integration tests (-tags=integration, which need Docker or ROBOTELOS_TEST_DATABASE_URL, like
# make test-integration) with coverage of every package, then the floors in .testcoverage.yml.
# -coverpkg=./... counts a line as covered by any test, so the whole module is measured, and a service that is
# tested against PostgreSQL counts for what those tests cover. The gate loads the packages of the profile with the
# same tags (GOFLAGS), or it cannot type-check the ones that exist only with them. The tag devtools brings in the
# sandbox of the local stack, which a release build does not carry (docs/architecture/fault-injection-strategy.md);
# the line before the gate runs the release variants of the two packages that differ. The lint sets the tag in .golangci.yml.
# The floors are checked in shards (scripts/coveragegate): with single-return-error-checks
# go-test-coverage type-checks every package with its dependencies and keeps it all in memory,
# more than 10 GB for this module, which a 7 GB CI runner does not have. A shard holds at most
# COVERAGE_PACKAGES_PER_SHARD packages (about 2.8 GB at 8), so the memory stays bounded as the module
# grows. The result is the same as in one run.
COVERAGE_PACKAGES_PER_SHARD ?= 8
coverage:
	$(GO) test -tags=integration,devtools -count=1 -timeout 30m -covermode=atomic -coverpkg=./... -coverprofile=cover.out ./...
	$(GO) test -count=1 ./cli/internal/devstack ./cli
	GOFLAGS=-tags=integration,devtools $(GO) run ./scripts/coveragegate --tool "$(GO_TEST_COVERAGE)" --profile cover.out --config .testcoverage.yml --packages-per-shard $(COVERAGE_PACKAGES_PER_SHARD)

# CI runs the same tests as `coverage` in COVERAGE_SHARDS parallel jobs (ci.yml, coverage-tests) and checks the
# floors once on the merged result (coverage-gate). coverage-tests runs the packages of shard COVERAGE_SHARD
# (scripts/coverage-shard.sh; the packages of COVERAGE_ALONE get a shard each) and writes its profile to
# $(COVERAGE_DIR)/cover.out. A package without tests is listed in one shard, and go test writes its blocks with a
# zero count there, so it still shows as uncovered after the merge, as in `coverage`.
COVERAGE_SHARDS ?= 5
COVERAGE_SHARD ?= 1
COVERAGE_ALONE ?= github.com/robotelos/robotelos/runtime/internal/suites/scenarios
COVERAGE_DIR ?= covdata
coverage-tests:
	mkdir -p "$(COVERAGE_DIR)"
	pkgs="$$($(GO) list -tags=integration,devtools ./... | bash scripts/coverage-shard.sh $(COVERAGE_SHARD) $(COVERAGE_SHARDS) $(COVERAGE_ALONE))"; \
	test -n "$$pkgs" || { echo "coverage shard $(COVERAGE_SHARD) of $(COVERAGE_SHARDS) has no packages"; exit 1; }; \
	$(GO) test -tags=integration,devtools -count=1 -timeout 30m -covermode=atomic -coverpkg=./... -coverprofile="$(COVERAGE_DIR)/cover.out" $$pkgs

# Merges the profiles of every directory matching $(COVERAGE_DIR)* into cover.out (scripts/covermerge adds the
# counts of a block that several shards measured), runs the tests that `coverage` runs without the integration
# tag, and checks the floors.
coverage-gate:
	$(GO) run ./scripts/covermerge --output cover.out $(COVERAGE_DIR)*/cover.out
	$(GO) test -count=1 ./cli/internal/devstack ./cli
	GOFLAGS=-tags=integration,devtools $(GO) run ./scripts/coveragegate --tool "$(GO_TEST_COVERAGE)" --profile cover.out --config .testcoverage.yml --packages-per-shard $(COVERAGE_PACKAGES_PER_SHARD)

coverage-shard-test:
	bash scripts/coverage-shard_test.sh

# The least-covered functions, for choosing what to test next. Generated code and command
# entry points are left out, as in the gate. Run `make coverage` first (or set GAPS=n).
coverage-gaps:
	@test -f cover.out || { echo "run make coverage first"; exit 1; }
	@$(GO) tool cover -func=cover.out | grep -v -E '\.pb\.go|/cmd/|/persistence/postgres/|/conversations/postgres/|^total' | awk '{p=$$NF; sub(/%/,"",p); if (p+0 < 100) print p "\t" $$1 "\t" $$2}' | sort -n | head -n $(GAPS)

# Documentation site (Hugo with Docsy, in site/). docs-deps installs PostCSS (npm) and Dart Sass
# (Hugo 0.170+). Production builds need Node 22 or later. Output: site/public/.
DOCS_SASS_PATH := $(CURDIR)/.cache/dart-sass/dart-sass

docs-deps:
	cd site && npm ci
	sh scripts/install-dart-sass.sh

docs-lint:
	cd site && node scripts/docs-lint.mjs

docs: docs-lint
	cp protocol/schema/robotelos-protocol-v1.schema.json site/assets/schema/
	PATH="$(DOCS_SASS_PATH):$$PATH" bash site/build.sh build --environment production --minify --gc

# Local dev: http://localhost:1313/ (config/development/hugo.yaml baseURL; not a repository subpath).
docs-serve:
	PATH="$(DOCS_SASS_PATH):$$PATH" bash site/build.sh server

# Production minify at canonical domain root: http://127.0.0.1:1313/
docs-preview:
	PATH="$(DOCS_SASS_PATH):$$PATH" bash site/build.sh server --environment production --minify --baseURL http://127.0.0.1:1313/

# Benchmarks of the delivery path. See docs/architecture/benchmarks.md.
#   make bench                              run, print
#   make bench-save NAME=before             run and keep the result in bench/before.txt
#   make bench-compare OLD=before NEW=after compare two saved results with benchstat
# Ten runs (BENCHCOUNT) are what benchstat needs to say whether a difference is real.
BENCH ?= .
BENCHPKGS ?= ./protocol/server/
BENCHTIME ?= 1s
BENCHCOUNT ?= 10
BENCHSTAT ?= go run golang.org/x/perf/cmd/benchstat@v0.0.0-20261009192801-be2c69fb417e

.PHONY: bench bench-save bench-compare
bench:
	$(GO) test -run '^$$' -bench '$(BENCH)' -benchtime $(BENCHTIME) -count $(BENCHCOUNT) $(BENCHPKGS)

bench-save:
	@test -n "$(NAME)" || { echo "usage: make bench-save NAME=<name>"; exit 1; }
	@mkdir -p bench
	$(GO) test -run '^$$' -bench '$(BENCH)' -benchtime $(BENCHTIME) -count $(BENCHCOUNT) $(BENCHPKGS) | tee bench/$(NAME).txt

bench-compare:
	@test -n "$(OLD)" -a -n "$(NEW)" || { echo "usage: make bench-compare OLD=<name> NEW=<name>"; exit 1; }
	$(BENCHSTAT) bench/$(OLD).txt bench/$(NEW).txt

# The voice quality loop (docs/architecture/voice-quality-test-plan.md). voice-check runs the
# tests that need no containers and then the whole chain over text and voice; voice-up keeps the
# chain running so that voice-run can be repeated within seconds while you work.
.PHONY: voice-check voice-up voice-run voice-down
voice-check:
	go -C voice test -count=1 -race . ./agent/... ./caller ./gateway ./inference/...
	go test -count=1 ./evalkit/evals ./evalkit/e2e ./evalkit/e2ecli ./evalkit/cmd/robotelos-e2e ./protocol/cmd/robotelos-mockserver ./protocol/answeringagent
	voice/scripts/chain-e2e.sh all
voice-up:
	voice/scripts/chain-e2e.sh up
voice-run:
	voice/scripts/chain-e2e.sh run
voice-down:
	voice/scripts/chain-e2e.sh down
