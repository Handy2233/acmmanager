GO ?= go
.PHONY: all tools

all: tools

tools:
	mkdir -p dist/bin
	cd server && $(GO) build -trimpath -o ../dist/bin/ ./cmd/...

-include scripts/local.mk
