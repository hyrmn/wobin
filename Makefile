SHELL := /bin/bash

.PHONY: all assets vendor css build fmt vet test test-e2e dev css-watch clean

all: assets build

vendor:
	npm run vendor

css:
	npm run build:css

assets: vendor css

build:
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -o bin/wobin-server ./cmd/wobin-server

fmt:
	gofmt -l -w cmd internal

vet:
	go vet ./...

test: vet
	go test ./...
	@if command -v dotnet >/dev/null 2>&1; then (cd clients/dotnet && dotnet test); else echo "dotnet not installed - skipping C# tests"; fi

test-e2e: assets
	npx playwright test -c tests/e2e/playwright.config.ts

dev: assets
	@echo "Serving on http://localhost:8080 (dev auth bypass ON; Ctrl-C to stop)"
	WOBIN_DEV_AUTH_BYPASS=true WOBIN_COOKIE_SECURE=false go run ./cmd/wobin-server

css-watch:
	npm run watch:css

clean:
	rm -rf bin
