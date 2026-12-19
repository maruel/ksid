# Test, lint, and format the repository.

.DEFAULT_GOAL := help
.PHONY: help test fix verify custom-gcl

# Rebuild when the plugin pins, linter version or Go toolchain change.
custom-gcl:
	@set -eu; \
	version=$$(go list -m -f '{{.Version}}' github.com/golangci/golangci-lint/v2); \
	go_platform=$$(go env GOVERSION GOOS GOARCH); \
	key=$$({ cat .custom-gcl.yml; printf '%s\n' "$$version" "$$go_platform"; } | git hash-object --stdin); \
	if [ -x custom-gcl ] && [ "$$key" = "$$(cat .custom-gcl.sha 2>/dev/null || :)" ]; then exit 0; fi; \
	tmp=$$(mktemp -d ./.custom-gcl.XXXXXXXX); \
	trap 'rm -rf "$$tmp"' EXIT; \
	go tool golangci-lint custom --version "$$version" --destination "$$tmp"; \
	"$$tmp/custom-gcl" version >/dev/null; \
	printf '%s\n' "$$key" > "$$tmp/key"; \
	rm -f .custom-gcl.sha; \
	mv -f "$$tmp/custom-gcl" custom-gcl; \
	mv -f "$$tmp/key" .custom-gcl.sha

# The one static gate. custom-gcl run also checks the gofmt and goimports
# formatters configured in .golangci.yml.
verify: custom-gcl
	@go mod tidy -diff
	@go run github.com/rhysd/actionlint/cmd/actionlint@v1.7.12
	@./custom-gcl config verify
	@./custom-gcl run --show-stats=false ./...
	@go tool addlicense -ignore '**/testdata/**' -check .
	@if git ls-files -s | awk '$$1 == "100755" { print $$4; found = 1 } END { exit !found }'; then echo 'Do not commit executables'; exit 1; fi

fix: custom-gcl
	@go mod tidy
	@# The standalone fixer can move methods across files.
	@go run github.com/maruel/methodfilecheck/cmd/methodfilecheck@$$(awk '/maruel\/methodfilecheck$$/ {getline; print $$2}' .custom-gcl.yml) -fix ./...
	@./custom-gcl run --show-stats=false ./... --fix
	@go tool golangci-lint fmt

test:
	@go test -timeout=600s -covermode=count -coverprofile coverage.txt -bench=. -benchtime=1x ./...

help:
	@echo 'ksid - sortable, compact time-based IDs'
	@echo ''
	@echo 'Available targets:'
	@printf '  %-14s - %s\n' 'make fix' 'Apply every autofix'
	@printf '  %-14s - %s\n' 'make verify' 'Static gate: golangci-lint, go mod tidy, actionlint, licenses, executables'
	@printf '  %-14s - %s\n' 'make test' 'Run Go tests with coverage and benchmark smoke checks'
