# syntax=docker/dockerfile:1

# 始终在构建机的原生架构上交叉编译，避免用 QEMU 模拟
FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
ARG TARGETOS TARGETARCH VERSION=dev
RUN --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags "-s -w -X main.version=$VERSION" -o /out/pixiv-widget ./cmd/pixiv-widget
RUN mkdir -p /out/data

# distroless 自带 CA 证书，不含 shell 等多余组件，默认以 uid 65532 运行
FROM gcr.io/distroless/static-debian13:nonroot
COPY --from=build /out/pixiv-widget /pixiv-widget
COPY --from=build --chown=65532:65532 /out/data /data

ENV LISTEN=:80 DATA_DIR=/data TZ=Asia/Shanghai
EXPOSE 80
VOLUME /data

HEALTHCHECK --interval=30s --timeout=6s --start-period=10s CMD ["/pixiv-widget", "healthcheck"]
ENTRYPOINT ["/pixiv-widget"]
