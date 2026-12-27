GO ?= go
NPM ?= npm
.PHONY: all tools web

all: tools web

tools:
	mkdir -p dist/bin
	cd server && $(GO) build -trimpath -o ../dist/bin/ ./cmd/...

web: web/node_modules/.package-lock.json
	$(NPM) --prefix web run build

web/node_modules/.package-lock.json: web/package.json web/package-lock.json
	$(NPM) --prefix web ci --no-audit --no-fund

-include scripts/local.mk
