VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
WEB_DIST := internal/webui/dist
LDFLAGS := -X main.version=$(VERSION)
PREFIX ?= /opt/postdare-go

.PHONY: web build release test test-race arch-guardrails error-codes check install-scripts

web:
	cd web && npm ci && npm run build
	rm -rf $(WEB_DIST)
	mkdir -p $(WEB_DIST)
	cp -R web/dist/. $(WEB_DIST)/
	touch $(WEB_DIST)/.gitkeep

build:
	mkdir -p bin
	CGO_ENABLED=0 go build -ldflags "$(LDFLAGS)" -o bin/postdare-go .

release: web
	mkdir -p bin
	GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -ldflags "$(LDFLAGS)" -o bin/postdare-go-linux-amd64 .
	GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -ldflags "$(LDFLAGS)" -o bin/postdare-go-linux-arm64 .

# The static check on its own, so that `check` can name it as a step of its
# own instead of hiding it inside `test`.
vet:
	go vet ./...

# `test` depends on `vet` rather than running it itself, so `make check` can
# list both without the static check running twice.
test: vet
	go test ./...

# The race detector needs cgo, so it cannot run where CGO_ENABLED=0 is set
# (the release builds do, but they are not the test environment). The race
# run is a separate target rather than part of `test` because it is the
# slower half of the loop: it is the check that catches a data race, and
# `test` stays the fast path. See AGENTS.md for what each target covers.
test-race:
	go test -race -count=1 ./...

# The architecture guardrails, proved rather than asserted.
#
# internal/archtest holds the constraints, and this script proves they work:
# it breaks every rule on purpose, one at a time, and checks that the
# guardrail goes red on the violation and comes back green after the restore.
# A check that has never gone red is a comment with a t.Fatalf in it.
#
# The script restores the files it touches with `git checkout`, so it refuses
# to run against a dirty tree -- a restore would otherwise throw away the
# reviewer's own work. Commit before running it.
arch-guardrails:
	bash scripts/prove-arch-guardrails.sh

# The error code table, checked against the code it is generated from.
#
# The table in skills/postdare-go-api/references/endpoints.md is generated
# from internal/apierr. The check fails when the two have drifted, which is
# the only way the table stays a description of the server rather than a
# document that used to be true.
#
# Python is not a build dependency, so the check skips itself when python3
# is absent -- the same way the Go test in scripts/ does.
error-codes:
	@if command -v python3 >/dev/null 2>&1; then \
		python3 scripts/gen-error-codes.py --check; \
	else \
		echo "python3 is not available; skipping the error code table check"; \
	fi

# The whole verification gate, in one command.
#
# Every guardrail the repository has, in the order that fails fastest:
#
#   vet             go vet ./...
#   test            go test ./...            (vet + test)
#   test-race       go test -race ./...      (every package)
#   arch-guardrails the architecture constraints, proved
#   error-codes     the generated error code table
#
# There is no CI yet -- the operator has not decided on it -- so this target
# is what the guardrails run under. Until CI exists, "make check" is the
# thing that has to be run before a change is called done: a change that has
# not been through this target has not been verified. See AGENTS.md.
check: vet test test-race arch-guardrails error-codes
	@echo ""
	@echo "ALL GUARDRAILS PASSED"
	@echo "  vet             go vet ./..."
	@echo "  test            go test ./..."
	@echo "  test-race       go test -race -count=1 ./..."
	@echo "  arch-guardrails scripts/prove-arch-guardrails.sh"
	@echo "  error-codes     scripts/gen-error-codes.py --check"

# Capture scripts ship with the binary that reads their output, so a release can
# install both and the pair never drifts. Machine-specific settings stay out of
# the script: see /etc/postdare-go/ai-review.env.
install-scripts:
	install -d $(DESTDIR)$(PREFIX)/bin
	install -m 0755 examples/ai-review $(DESTDIR)$(PREFIX)/bin/ai-review
