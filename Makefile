GO ?= go
NPM ?= npm
.PHONY: all tools web release
VERSION = $(shell sed -n 's/^const version = "\(.*\)"/\1/p' server/cmd/acm/main.go)
RELEASE_ARCH ?= $(shell $(GO) env GOARCH)
BUNDLE = acm-manager-$(VERSION)-linux-$(RELEASE_ARCH)

all: tools web

tools:
	mkdir -p dist/bin
	cd server && $(GO) build -trimpath -o ../dist/bin/ ./cmd/...

web: web/node_modules/.package-lock.json
	$(NPM) --prefix web run build

web/node_modules/.package-lock.json: web/package.json web/package-lock.json
	$(NPM) --prefix web ci --no-audit --no-fund

# Native Linux bundle for a host with PostgreSQL. Build in a fresh directory
# so previous archives, local secrets and test data cannot enter the release.
release: web
	@set -eu; umask 022; \
	case "$(RELEASE_ARCH)" in amd64|arm64) ;; *) echo 'Use RELEASE_ARCH=amd64 or arm64' >&2; exit 1;; esac; \
	test -n "$(VERSION)"; \
	mkdir -p dist tmp; \
	work=$$(mktemp -d "$(CURDIR)/tmp/package.XXXXXXXX"); \
	trap 'rm -rf -- "$$work"' EXIT; \
	out="$$work/$(BUNDLE)"; \
	mkdir -p "$$out/bin" "$$out/db/migrations" "$$out/web/dist/assets" "$$out/deploy" "$$out/api"; \
	(cd server && CGO_ENABLED=0 GOOS=linux GOARCH=$(RELEASE_ARCH) $(GO) build -mod=readonly -trimpath -buildvcs=false -ldflags="-s -w" -o "$$out/bin/acm" ./cmd/acm); \
	install -m 0644 db/schema.sql db/metrics.sql "$$out/db/"; \
	install -m 0644 db/migrations/*.sql "$$out/db/migrations/"; \
	install -m 0644 web/dist/index.html web/dist/mark.svg "$$out/web/dist/"; \
	install -m 0644 web/dist/assets/*.js web/dist/assets/*.css "$$out/web/dist/assets/"; \
	install -m 0644 web/dist/assets/acm-luogu-*.zip "$$out/web/dist/assets/"; \
	install -m 0644 deploy/acm-manager.env.example deploy/acm-manager.service "$$out/deploy/"; \
	install -m 0644 api/openapi.yaml "$$out/api/"; \
	install -m 0644 deploy/INSTALL.md "$$out/README.md"; \
	(cd "$$work" && tar --sort=name --mtime='@0' --owner=0 --group=0 --numeric-owner -cf bundle.tar "$(BUNDLE)" && \
	  gzip -n -c bundle.tar > "$(BUNDLE).tar.gz" && sha256sum "$(BUNDLE).tar.gz" > "$(BUNDLE).tar.gz.sha256"); \
	mv "$$work/$(BUNDLE).tar.gz" "$$work/$(BUNDLE).tar.gz.sha256" dist/; \
	printf '%s\n' "dist/$(BUNDLE).tar.gz"

-include scripts/local.mk
