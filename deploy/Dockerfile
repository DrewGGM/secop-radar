# The service image: compose builds it, and the public instance will run it
# (T-008). Build it from the repository root: docker build -f deploy/Dockerfile .
# Base images are pinned by digest; Dependabot proposes the updates.

# The interface is compiled first because the binary embeds web/dist.
FROM node:24.22.2-trixie-slim@sha256:0820eaa85e07d0490446dd01d14707e17e6108a36988cf374899cd057eb3812d AS web
WORKDIR /src/web
RUN npm install --global --no-fund --no-audit pnpm@11.17.0
COPY web/package.json web/pnpm-lock.yaml web/pnpm-workspace.yaml ./
RUN pnpm install --frozen-lockfile
COPY web/ ./
RUN pnpm build

# cgo stays on: the SQL parser of ADR-0005 needs it, so the final image has to
# carry glibc (TD-6).
FROM golang:1.26.12-trixie@sha256:b2c8c53becd3d01a624909c470eb30447fd04bbdd6785b24dfc6ec9842f73045 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download && go mod verify
COPY cmd/ cmd/
COPY internal/ internal/
COPY migrations/ migrations/
COPY web/*.go web/
COPY --from=web /src/web/dist web/dist
RUN CGO_ENABLED=1 go build -trimpath -tags ui -ldflags="-s -w" -o /out/radar ./cmd/radar

FROM debian:trixie-slim@sha256:a72b4433de1cf7d6bae0c4cee74d0547f58601a643b3375f070c51600d63b6b2
COPY --from=build /out/radar /usr/local/bin/radar
USER 10001:10001
EXPOSE 8080
# The slim image has no HTTP client, and installing one only for this would
# widen the image; bash can speak enough HTTP/1.0 to read the status line. It
# assumes the default RADAR_HTTP_ADDR of :8080.
HEALTHCHECK --interval=30s --timeout=3s --start-period=30s --start-interval=1s --retries=3 \
    CMD ["bash", "-c", "exec 3<>/dev/tcp/127.0.0.1/8080 && printf 'GET /healthz HTTP/1.0\\r\\nHost: localhost\\r\\n\\r\\n' >&3 && head -n 1 <&3 | grep -q ' 200 '"]
ENTRYPOINT ["radar"]
CMD ["serve"]
