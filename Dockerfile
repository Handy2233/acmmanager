FROM node:24-bookworm-slim AS web
RUN apt-get update && apt-get install -y --no-install-recommends make python3 && rm -rf /var/lib/apt/lists/*
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY web/index.html web/vite.config.ts web/tsconfig.json ./
COPY web/public/ public/
COPY web/src/ src/
COPY extension/ /src/extension/
RUN npm run build

FROM golang:1.26-bookworm AS backend
ENV CGO_ENABLED=0 GOTOOLCHAIN=local
WORKDIR /src/server
COPY server/go.mod server/go.sum ./
RUN go mod download && go mod verify
COPY server/cmd/acm/ cmd/acm/
COPY server/internal/ internal/
RUN go build -mod=readonly -trimpath -buildvcs=false -ldflags="-s -w" -o /out/acm ./cmd/acm

FROM alpine:3.24
RUN addgroup -S -g 10001 acm && adduser -S -D -H -u 10001 -G acm acm
WORKDIR /app
COPY --from=backend /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=backend /out/acm /usr/local/bin/acm
COPY --from=web /src/web/dist/ web/dist/
COPY db/ db/
ENV ACM_LISTEN=0.0.0.0:8080 ACM_DB_DIR=/app/db ACM_WEB_DIR=/app/web/dist
USER 10001:10001
EXPOSE 8080
HEALTHCHECK --interval=15s --timeout=5s --start-period=10s --retries=3 \
    CMD ["wget", "-q", "-T", "3", "-O", "/dev/null", "http://127.0.0.1:8080/healthz"]
ENTRYPOINT ["/usr/local/bin/acm"]
CMD ["serve"]
