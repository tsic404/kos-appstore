# Local entry points for the appstore product. CI runs `lint`, `unit`,
# `coverage` and `integration`, one step per target; `package` builds the
# artifact a release publishes. Nothing here pushes or publishes: the
# repository is the delivery.

SHELL := /bin/sh
GO ?= go
JS ?= node
ENVTEST_K8S_VERSION ?= 1.37.0
ENVTEST_ASSETS ?= $(CURDIR)/bin/envtest
# The release publishes one sha512 sidecar per archive; hosts without coreutils
# can pass SHA512SUM="shasum -a 512".
SHA512SUM ?= sha512sum
PLATFORM := $(shell $(GO) env GOOS)-$(shell $(GO) env GOARCH)
ENVTEST_ARCHIVE := envtest-v$(ENVTEST_K8S_VERSION)-$(PLATFORM).tar.gz
ENVTEST_URL := https://github.com/kubernetes-sigs/controller-tools/releases/download/envtest-v$(ENVTEST_K8S_VERSION)/$(ENVTEST_ARCHIVE)
ENVTEST_STAMP := $(ENVTEST_ASSETS)/.version
# Binaries a usable asset directory must provide; the re-download decision and
# the post-unpack check read this same list, so a partial unpack stays unusable.
ENVTEST_BINARIES := kube-apiserver etcd

.PHONY: all fmt-check vet js-check lint unit integration coverage coverage-check package envtest-version envtest-assets clean

all: lint unit coverage

# fmt-check fails on any file gofmt would rewrite, so a stale format cannot hide
# behind a passing test run.
fmt-check:
	@unformatted=$$(gofmt -l $$(git ls-files '*.go')); \
	if [ -n "$$unformatted" ]; then \
		echo "gofmt required for:"; echo "$$unformatted"; exit 1; \
	fi

vet:
	$(GO) vet ./...

# js-check parses every browser module before a browser ever loads one: the
# asset ships as it is, so a syntax error would otherwise surface only at
# runtime.
js-check:
	@for file in $$(git ls-files '*.js'); do $(JS) --check "$$file" || exit 1; done

lint: fmt-check vet js-check

# unit runs the migrated unit tests: every Go package that ships production code
# and the window's browser-side cases. No kube-apiserver, no network and no
# install are involved, which is what makes this the coverage denominator.
unit:
	$(GO) test ./appcenter ./artifact ./assets ./catalogue ./declaration ./cmd/... -count=1
	@files=$$(git ls-files --cached --others --exclude-standard -- ':(glob)tests/unit/**/*.test.js'); $(JS) --test $$files

# integration keeps the contract evidence that needs a live page shell or a
# control-plane API; it is deliberately not part of the coverage denominator.
integration: envtest-assets
# One package at a time: each case boots its own etcd and kube-apiserver, and
# the harness lets envtest bind the default ports, so packages must not overlap.
	KUBEBUILDER_ASSETS="$(ENVTEST_ASSETS)" $(GO) test ./tests/integration/... -count=1 -p 1 -v

# coverage is the one gate: raw Go statement counts and Node line counts, with
# the Node source-completeness guard. COVERAGE_MIN, GO_RUN and NODE_NAME_PATTERN
# lower the threshold or select a real subset without changing the denominator.
coverage:
	@status=0; \
	COVERAGE_MIN=$(COVERAGE_MIN) GO_RUN='$(GO_RUN)' GO=$(GO) bash hack/coverage.sh go || status=1; \
	COVERAGE_MIN=$(COVERAGE_MIN) NODE_NAME_PATTERN='$(NODE_NAME_PATTERN)' JS=$(JS) bash hack/coverage.sh node || status=1; \
	exit $$status

# coverage-check runs the gate's refusal paths against the reports `make
# coverage` left behind: a gate that accepted an unusable threshold or a broken
# report fails the job here instead of passing quietly.
coverage-check:
	@bash hack/coverage-gate-test.sh

# package writes the archive and its digest under dist/, which is what the
# installer fetches and the system component names (KOSD-C-17).
package:
	$(GO) run ./cmd/kos-appstore -out dist

# envtest-version is the only place the pinned control-plane version is written
# down: CI reads it for the cache key, so the two cannot drift apart.
envtest-version:
	@echo $(ENVTEST_K8S_VERSION)

# envtest-assets unpacks the pinned control plane only after the published
# sha512 matches. The stamp is written last, and only once both binaries are
# executable: a failed unpack leaves no ready marker, so the next run re-downloads.
envtest-assets:
	@set -e; \
	has_binaries() { \
		for b in $(ENVTEST_BINARIES); do [ -x "$(ENVTEST_ASSETS)/$$b" ] || return 1; done; \
	}; \
	if [ "$$(cat "$(ENVTEST_STAMP)" 2>/dev/null)" = "$(ENVTEST_K8S_VERSION)" ] && has_binaries; then \
		exit 0; \
	fi; \
	echo "downloading $(ENVTEST_URL)"; \
	tmp=$$(mktemp -d); \
	trap 'rm -rf "$$tmp"' EXIT; \
	curl -fsSL "$(ENVTEST_URL)" -o "$$tmp/$(ENVTEST_ARCHIVE)"; \
	curl -fsSL "$(ENVTEST_URL).sha512" -o "$$tmp/$(ENVTEST_ARCHIVE).sha512"; \
	want=$$(cut -d' ' -f1 "$$tmp/$(ENVTEST_ARCHIVE).sha512"); \
	got=$$($(SHA512SUM) "$$tmp/$(ENVTEST_ARCHIVE)" | cut -d' ' -f1); \
	if [ -z "$$want" ] || [ "$$want" != "$$got" ]; then \
		echo "sha512 mismatch for $(ENVTEST_ARCHIVE)" >&2; \
		exit 1; \
	fi; \
	rm -rf "$(ENVTEST_ASSETS)"; \
	mkdir -p "$(ENVTEST_ASSETS)"; \
	tar -xzf "$$tmp/$(ENVTEST_ARCHIVE)" -C "$(ENVTEST_ASSETS)" --strip-components=2 "controller-tools/envtest"; \
	if ! has_binaries; then \
		echo "envtest assets incomplete: $(ENVTEST_BINARIES) must be executable under $(ENVTEST_ASSETS)" >&2; \
		exit 1; \
	fi; \
	printf '%s\n' "$(ENVTEST_K8S_VERSION)" > "$(ENVTEST_STAMP)"

# The gate's knobs: a lower threshold or a selected subset are for exercising
# the pass and fail paths; the CI step passes none of them.
COVERAGE_MIN ?= 80
GO_RUN ?= .
NODE_NAME_PATTERN ?=

clean:
	rm -rf bin dist
