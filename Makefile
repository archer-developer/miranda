.PHONY: build run fmt lint vulncheck test test-integration check css tools deploy

build:
	CGO_ENABLED=0 go build -o miranda ./cmd/miranda

run: build
	./miranda

fmt:
	gofmt -w .
	goimports -w .

lint:
	golangci-lint run ./...

vulncheck:
	govulncheck ./...

test:
	go test ./... -race

# The whole suite, plus the tests that need the real miranda-auth
# (authtest.StartBinary; they skip under plain `make test`): builds it from
# the sibling repository into a temp dir and points MIRANDA_AUTH_BIN at it.
# Without that repository it fails (so does `make check`, which runs it)
# rather than quietly skipping the real-service tests.
MIRANDA_AUTH_SRC ?= ../miranda-auth
test-integration:
	@test -f "$(MIRANDA_AUTH_SRC)/go.mod" || { \
	  echo "test-integration: miranda-auth not found at MIRANDA_AUTH_SRC=$(MIRANDA_AUTH_SRC)." >&2; \
	  echo "Clone it next to this repository or set MIRANDA_AUTH_SRC=<path>; 'make test' runs the suite without the real-service tests." >&2; \
	  exit 1; }
	@echo "test-integration: miranda-auth from $(MIRANDA_AUTH_SRC) at $$(git -C "$(MIRANDA_AUTH_SRC)" describe --always --dirty 2>/dev/null || echo 'an unknown commit')"
	@bin="$$(mktemp -d)"; trap 'rm -rf "$$bin"' EXIT; \
	CGO_ENABLED=0 go build -C "$(MIRANDA_AUTH_SRC)" -o "$$bin/miranda-auth" ./cmd/miranda-auth && \
	MIRANDA_AUTH_BIN="$$bin/miranda-auth" go test ./... -race -count=1

# test-integration is the whole `make test` suite plus the real-service tests.
check: fmt lint vulncheck test-integration

css:
	./scripts/build-css.sh

tools:
	./scripts/download-tailwindcli.sh
	go install golang.org/x/tools/cmd/goimports@latest
	go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@latest
	go install golang.org/x/vuln/cmd/govulncheck@latest

deploy:
	./scripts/deploy.sh
