# syntax=docker/dockerfile:1
FROM --platform=$BUILDPLATFORM golang:1.26-alpine AS build
ARG TARGETOS TARGETARCH VERSION=dev
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags "-s -w -X main.version=$VERSION" -o /out/badgarr . && mkdir -p /out/data

# distroless: no shell, no package manager, runs as a non-root user.
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/badgarr /badgarr
# An empty /data owned by the non-root user, so a new Docker volume is writable.
COPY --from=build --chown=65532:65532 /out/data /data
ENV BADGARR_DATA=/data BADGARR_LISTEN=:7979
VOLUME /data
EXPOSE 7979
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s CMD ["/badgarr", "healthcheck"]
ENTRYPOINT ["/badgarr"]
