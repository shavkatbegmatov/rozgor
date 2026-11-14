# syntax=docker/dockerfile:1
#
# Roʻzgʻor production image: one static Go binary with the SPA embedded.
# Build context is the repository root:
#   docker build --build-arg VERSION=$(git rev-parse HEAD) -t rozgor .
# Built only in GitHub Actions; the server never builds, it only pulls.

# ── 1. Web (React SPA) ────────────────────────────────────────────────
FROM node:24-alpine AS web
WORKDIR /web
# Dependencies first so the npm ci layer is reused while the lockfile is unchanged.
COPY rozgor-web/package.json rozgor-web/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY rozgor-web/ ./
# Generated API types (src/api/schema.d.ts) are committed, so docs/ is not needed here.
RUN npm run build

# ── 2. API (Go) ───────────────────────────────────────────────────────
FROM golang:1.27-alpine AS api
WORKDIR /src
# Module download as its own cached layer.
COPY rozgor-api/go.mod rozgor-api/go.sum ./
RUN go mod download
COPY rozgor-api/ ./
# The SPA is embedded from internal/webui/dist (see CLAUDE.md).
RUN rm -rf internal/webui/dist
COPY --from=web /web/dist ./internal/webui/dist
ARG VERSION=dev
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath \
    -ldflags "-s -w -X main.version=${VERSION}" \
    -o /out/server ./cmd/server

# ── 3. Runtime ────────────────────────────────────────────────────────
# distroless/static: no shell, no package manager; ships CA certificates and tzdata.
# The :nonroot tag already runs as uid 65532.
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=api /out/server /server
EXPOSE 8080
# No shell or wget here, so the binary checks itself.
HEALTHCHECK --interval=15s --timeout=3s --start-period=20s --retries=5 \
    CMD ["/server", "-healthcheck"]
ENTRYPOINT ["/server"]
