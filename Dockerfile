# syntax=docker/dockerfile:1
FROM --platform=$BUILDPLATFORM golang:1.25-alpine AS build
ARG TARGETOS
ARG TARGETARCH
WORKDIR /src
ENV CGO_ENABLED=0
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY cmd/ ./cmd/
COPY internal/ ./internal/
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    GOOS=${TARGETOS:-linux} GOARCH=${TARGETARCH:-amd64} go build -mod=readonly -trimpath -ldflags="-s -w" -o /out/kindlesyncer ./cmd/kindlesyncer

FROM alpine:3.22 AS runtime-files
RUN apk add --no-cache ca-certificates \
    && mkdir -p /rootfs/data /rootfs/run/secrets /rootfs/etc/kindlesyncer /rootfs/tmp \
    && chown 10001:10001 /rootfs/data /rootfs/run/secrets \
    && chmod 0700 /rootfs/data /rootfs/run/secrets \
    && chmod 1777 /rootfs/tmp

FROM scratch AS runtime
COPY --from=runtime-files /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=runtime-files /rootfs/ /
COPY --from=build --chmod=0555 /out/kindlesyncer /usr/local/bin/kindlesyncer
COPY --chmod=0644 deploy/config.json /etc/kindlesyncer/config.json
USER 10001:10001
WORKDIR /data
HEALTHCHECK --interval=30s --timeout=5s --start-period=15s --retries=3 \
    CMD ["/usr/local/bin/kindlesyncer", "--healthcheck-url", "http://127.0.0.1:18080/health"]
ENTRYPOINT ["/usr/local/bin/kindlesyncer"]
CMD ["--config", "/etc/kindlesyncer/config.json"]
