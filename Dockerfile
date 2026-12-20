# syntax=docker/dockerfile:1
# The web UI (React) is built first, then embedded in the Go server.
FROM --platform=$BUILDPLATFORM node:22-alpine AS web
WORKDIR /web
COPY web/package.json web/package-lock.json ./
# --ignore-scripts: no dependency runs code while installing (none needs to).
RUN npm ci --ignore-scripts --no-audit --no-fund
COPY web/ ./
RUN npm run build:site

FROM --platform=$BUILDPLATFORM golang:1.26-alpine AS build
ARG TARGETOS TARGETARCH VERSION=dev
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web /web/dist ./web/dist
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags "-s -w -X main.version=$VERSION" -o /out/badgarr . && mkdir -p /out/data

# distroless: no shell, no package manager, runs as a non-root user.
FROM gcr.io/distroless/static-debian13:nonroot
COPY --from=build /out/badgarr /badgarr
# BadgARR's licence and the licences of the software built into it.
COPY --from=build /src/LICENSE /src/internal/badgekit/THIRD_PARTY_NOTICES.txt /licenses/
# An empty /data owned by the non-root user, so a new Docker volume is writable.
COPY --from=build --chown=65532:65532 /out/data /data
ENV BADGARR_DATA=/data BADGARR_LISTEN=:7979
VOLUME /data
EXPOSE 7979 7980
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s CMD ["/badgarr", "healthcheck"]
ENTRYPOINT ["/badgarr"]
