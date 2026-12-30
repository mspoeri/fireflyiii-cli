MODULE      = $(shell go list -m)
APP         := ff3
BUILD_DIR   := build
REPORTS_DIR := $(BUILD_DIR)/reports
BIN_DIR     := $(BUILD_DIR)/bin
DIST_DIR    := $(BUILD_DIR)/dist
DIST_PLATFORMS ?= linux/amd64 linux/arm64 darwin/amd64 darwin/arm64
comma       := ,

VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT  ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo none)
LDFLAGS = -s -w \
	-X $(MODULE)/internal/version.Version=$(VERSION) \
	-X $(MODULE)/internal/version.Commit=$(COMMIT)

IMAGE_PREFIX ?= $(notdir $(MODULE))
PLATFORM     ?= linux/$(shell go env GOARCH)
DOCKER_FLAGS ?= --load

# Firefly III for the e2e and contract tests and `make firefly-up`, in CI and locally. The digest pins the image; the
# tag documents it (fireflyiii/core:version-6.7.25).
E2E_FIREFLY_IMAGE ?= fireflyiii/core:version-6.7.25@sha256:725ab52491ee85353234440e831e649b6bf35de84c6d2ee283324cfe055f0d60
# PostgreSQL of every Firefly III instance, one container per instance; pinned the same way (postgres:18.7-alpine).
E2E_POSTGRES_IMAGE ?= postgres:18.7-alpine@sha256:8b91ad9fee480dd9c050dd82285299bd6922db2a7cf19afb00fdb936ec561ce5
# The tests of test/e2e that are end-to-end tests. `make contract-test` runs all others, so no test is left out.
E2E_TESTS := ^(TestCLISuite|TestFirefly)$$
# `go test -timeout` of the contract tests; Go's default of 10m is too short on a slow runner, because the run covers
# every command group and starts several Firefly III instances. 30m leaves room for slow runners and for more tests.
# Keep both limits below `timeout-minutes` of their jobs (_verify-contract.yaml, nightly-contract.yaml and
# pull-request.yaml in .github/workflows), so that the test binary panics with a goroutine dump and the reports are
# uploaded before the job is cancelled.
CONTRACT_TIMEOUT ?= 30m
# The same for the e2e tests, which are few.
E2E_TIMEOUT ?= 10m
# Lowest unit test coverage in percent that `make unit-test` accepts. It is compared with the figure that
# `make coverage` shows, which is rounded to one decimal: 94.95 is shown as 95.0% and passes.
COVERAGE_MIN := 95
# Lowest test efficacy in percent that `make mutation-test` accepts: the killed mutants among the killed and survived
# ones. 100 is not a goal, because some mutants change nothing that a test could see. The limit is a few points
# below what the tests reach, so that a single new survivor does not fail the run.
MUTATION_EFFICACY_MIN := 90
# Fewest mutants that `make mutation-test` must have tested. Gremlins also succeeds if it finds none, for example
# because a pattern excludes too much. The limit is well below the real number, which changes with the code.
MUTATION_TESTED_MIN := 300
# The check of that number in the report. It is a variable, because make joins its lines: in a recipe, jq would get the
# backslashes and refuse them.
MUTATION_CHECK = input.verdict.tested | if type == "number" and . >= $(MUTATION_TESTED_MIN) \
	then "Tested mutants: \(.) (minimum $(MUTATION_TESTED_MIN))" \
	else "Error: only \(. // 0) mutants were tested, the minimum is $(MUTATION_TESTED_MIN)\n" | halt_error(1) end
# Mutants tested at the same time, each on one CPU. Half of the CPUs, so that a developer can go on working and no
# mutant times out only because the machine is busy. CI uses all CPUs, because its runner does nothing else.
MUTATION_WORKERS ?= $(shell echo $$((($$(getconf _NPROCESSORS_ONLN) + 1) / 2)))
# Host port of `make firefly-up`.
FIREFLY_PORT      ?= 8080
FIREFLY_SCRIPT    := test/e2e/firefly/firefly.sh

GO_TOOL := go tool -modfile=tools/go.mod
GOTESTSUM := $(GO_TOOL) gotest.tools/gotestsum --format pkgname

ACTIONLINT := go tool -modfile=.github/tools/go.mod github.com/rhysd/actionlint/cmd/actionlint

##@ General

.PHONY: help
help: ## Show this help.
	@awk 'BEGIN {FS = ":.*##"; printf "\nUsage:\n  make \033[36m<target>\033[0m\n"} \
		/^[a-zA-Z_0-9-]+:.*?##/ { printf "  \033[36m%-18s\033[0m %s\n", $$1, $$2 } \
		/^##@/ { printf "\n\033[1m%s\033[0m\n", substr($$0, 5) }' $(MAKEFILE_LIST)

.PHONY: clean
clean: ## Remove the build directory.
	rm -rf $(BUILD_DIR)

##@ Development

.PHONY: hooks
hooks: ## Activate the git hooks in .githooks for this clone and its worktrees (once per clone).
	git config --local core.hooksPath .githooks

.PHONY: generate
generate: ## Run go generate.
	go generate ./...

.PHONY: fmt
fmt: ## Format the code (gofmt, gofumpt and goimports through golangci-lint).
	$(GO_TOOL) github.com/golangci/golangci-lint/v2/cmd/golangci-lint fmt

.PHONY: lint
lint: ## Run golangci-lint.
	$(GO_TOOL) github.com/golangci/golangci-lint/v2/cmd/golangci-lint run

.PHONY: lint-fix
lint-fix: ## Run golangci-lint and apply automatic fixes.
	$(GO_TOOL) github.com/golangci/golangci-lint/v2/cmd/golangci-lint run --fix

.PHONY: lint-files
lint-files: lint-actions lint-yaml lint-markdown lint-shell ## Lint workflows, YAML, Markdown and shell scripts like CI does.

.PHONY: lint-actions
lint-actions: ## Lint the GitHub Actions workflows with actionlint.
	$(ACTIONLINT) -config-file .github/configs/actionlint.yaml

.PHONY: lint-yaml
lint-yaml: ## Lint tracked YAML files with yamllint (needs yamllint; CI uses the runner image version).
	@command -v yamllint >/dev/null || { echo "yamllint is not installed"; exit 1; }
	git ls-files -z '*.yaml' '*.yml' | xargs -0 -r yamllint --strict -c .github/configs/yamllint.yaml

.PHONY: lint-markdown
lint-markdown: ## Lint Markdown files with markdownlint-cli2 (needs npm).
	@command -v npm >/dev/null || { echo "npm is not installed"; exit 1; }
	npm ci --ignore-scripts --prefix .github/tools
	git ls-files -z --cached --others --exclude-standard '*.md' ':!:**/node_modules/**' | \
		xargs -0 -r .github/tools/node_modules/.bin/markdownlint-cli2 --config .github/configs/markdownlint.yaml

.PHONY: lint-shell
lint-shell: ## Lint tracked shell scripts and git hooks with shellcheck (needs shellcheck; CI uses the runner image version).
	@command -v shellcheck >/dev/null || { echo "shellcheck is not installed"; exit 1; }
	git ls-files -z '*.sh' '.githooks/*' | xargs -0 -r shellcheck

.PHONY: vuln
vuln: ## Check dependencies for known vulnerabilities.
	$(GO_TOOL) golang.org/x/vuln/cmd/govulncheck ./...

.PHONY: run-ff3
run-ff3: ## Run the CLI with ARGS="version".
	go run ./cmd/ff3 $(ARGS)

##@ Testing

.PHONY: unit-test
unit-test: ## Run unit tests with race detector, write reports to build/reports and check the coverage.
	@mkdir -p $(REPORTS_DIR)
	$(GOTESTSUM) --junitfile $(REPORTS_DIR)/unit-tests.xml -- \
		-tags unit -race -count=1 -coverprofile $(BUILD_DIR)/unit-coverage.raw ./...
	@# Generated code is not production code of this project; it is left out of the coverage figure. The report is
	@# written only after a run without failed tests.
	@grep -v '\.gen\.go:' $(BUILD_DIR)/unit-coverage.raw > $(REPORTS_DIR)/unit-coverage.out || \
		{ echo "Error: the coverage profile $(BUILD_DIR)/unit-coverage.raw is missing or empty" >&2; exit 1; }
	@go tool cover -func=$(REPORTS_DIR)/unit-coverage.out > $(REPORTS_DIR)/unit-coverage.txt
	@awk -v min=$(COVERAGE_MIN) '/^total:/ { total = $$NF } END { \
		if (total + 0 >= min) { print "Unit test coverage: " total " (threshold " min "%)"; exit } \
		print "Error: unit test coverage is " total ", the threshold is " min "%; \047make coverage\047 shows the gaps" \
			> "/dev/stderr"; \
		exit 1 }' $(REPORTS_DIR)/unit-coverage.txt

.PHONY: coverage
coverage: ## Print the unit test coverage per function (run unit-test first).
	go tool cover -func=$(REPORTS_DIR)/unit-coverage.out

.PHONY: mutation-test
mutation-test: ## Change the code in small ways, check that the unit tests notice, write a report (needs jq).
	@command -v jq >/dev/null || { echo "jq is not installed"; exit 1; }
	@mkdir -p $(REPORTS_DIR)
	@# --cross-package also runs the tests of the packages that use the changed one. The limits stop mutants that loop
	@# or allocate without end, before a test could kill some of them; these count neither as killed nor as survived.
	@# The unchanged tests of a package need at most about 330 MiB, and the slowest kill on CI took 6 s.
	$(GO_TOOL) github.com/go-gremlins/gremlins/cmd/gremlins unleash . --tags unit --schemata --cross-package \
		--exclude-files '\.gen\.go$$' --exclude-files '^test/' \
		--workers $(MUTATION_WORKERS) --test-cpu 1 --test-memory-limit 1G --timeout-max 30s \
		--threshold-efficacy $(MUTATION_EFFICACY_MIN) \
		--output-statuses lctvsref --output-diff-statuses l --output $(REPORTS_DIR)/mutation.json
	@# With -n and input, an empty file is an error.
	@jq -rn '$(MUTATION_CHECK)' $(REPORTS_DIR)/mutation.json

.PHONY: integration-test
integration-test: ## Run integration tests with race detector and write the report to build/reports.
	@mkdir -p $(REPORTS_DIR)
	$(GOTESTSUM) --junitfile $(REPORTS_DIR)/integration-tests.xml -- \
		-tags integration -race -count=1 ./...

e2e-test contract-test: export E2E_POSTGRES_IMAGE := $(E2E_POSTGRES_IMAGE)
e2e-test contract-test: export E2E_FIREFLY_IMAGE := $(E2E_FIREFLY_IMAGE)
# The pkgname format hides the log of passing tests, so the Firefly III start-up times are taken from the events.
START_TIMES = sed -n 's/.*"Output":"[^"]*: \(Firefly III [^"]* ready at [^"]*\)\\n".*/\1/p'

.PHONY: e2e-test
e2e-test: export E2E_CLI_IMAGE ?= $(IMAGE_PREFIX)/ff3:local
e2e-test: ## Run end-to-end tests against the existing container image (does not build it, see `make docker`).
	@mkdir -p $(REPORTS_DIR)
	$(GOTESTSUM) --junitfile $(REPORTS_DIR)/e2e-tests.xml --jsonfile $(REPORTS_DIR)/e2e-tests.json -- \
		-tags e2e -count=1 -timeout $(E2E_TIMEOUT) -run '$(E2E_TESTS)' ./test/e2e/...
	@$(START_TIMES) $(REPORTS_DIR)/e2e-tests.json

# The program that `make build` writes is always built first, also when E2E_CLI_BINARY names it, so that no old one is
# tested. Any other binary is tested as it is.
.PHONY: contract-test
contract-test: $(if $(filter-out $(abspath $(BIN_DIR)/$(APP)),$(abspath $(E2E_CLI_BINARY))),,build) ## Run the contract tests: ff3 as a program against a real Firefly III.
	@mkdir -p $(REPORTS_DIR)
	E2E_CLI_BINARY='$(abspath $(or $(E2E_CLI_BINARY),$(BIN_DIR)/$(APP)))' \
		$(GOTESTSUM) --junitfile $(REPORTS_DIR)/contract-tests.xml --jsonfile $(REPORTS_DIR)/contract-tests.json -- \
		-tags e2e -count=1 -timeout $(CONTRACT_TIMEOUT) -skip '$(E2E_TESTS)' ./test/e2e/...
	@$(START_TIMES) $(REPORTS_DIR)/contract-tests.json

.PHONY: firefly-up
firefly-up: ## Start the e2e Firefly III on FIREFLY_PORT and print its FIREFLY_* exports.
	@$(FIREFLY_SCRIPT) up --image $(E2E_FIREFLY_IMAGE) --postgres-image $(E2E_POSTGRES_IMAGE) --port $(FIREFLY_PORT)

.PHONY: firefly-down
firefly-down: ## Remove the Firefly III of firefly-up with its PostgreSQL and network.
	@$(FIREFLY_SCRIPT) down

##@ Build

.PHONY: build
build: ## Build the host binary into build/bin.
	@mkdir -p $(BIN_DIR)
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o $(BIN_DIR)/$(APP) ./cmd/$(APP)

.PHONY: dist
dist: ## Cross-compile for linux and darwin on amd64 and arm64 into build/dist.
	@mkdir -p $(DIST_DIR)
	@# Without -buildvcs=false, Go writes the checked-out commit into the binaries. For a release that is the temporary
	@# merge commit of the pull request, so nobody could build the same files from the tag.
	@for platform in $(DIST_PLATFORMS); do \
		os=$${platform%/*}; arch=$${platform#*/}; \
		echo "build $(DIST_DIR)/$(APP)_$${os}_$${arch}"; \
		CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch go build -trimpath -buildvcs=false -ldflags "$(LDFLAGS)" \
			-o $(DIST_DIR)/$(APP)_$${os}_$${arch} ./cmd/$(APP) || exit 1; \
	done

.PHONY: docker
docker: DIST_PLATFORMS = $(subst $(comma), ,$(PLATFORM))
docker: dist ## Build the linux binaries and the container image (host platform, loaded into the local daemon).
	@$(MAKE) --no-print-directory images

.PHONY: images
images: ## Package the existing linux binaries in build/dist into a container image, tagged <VERSION> and local.
	docker buildx build --platform $(PLATFORM) \
		-t $(IMAGE_PREFIX)/$(APP):$(VERSION) -t $(IMAGE_PREFIX)/$(APP):local $(DOCKER_FLAGS) .
