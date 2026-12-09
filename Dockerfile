# 在构建阶段打包 React 管理页。运行时仍由 Go 提供静态资源。
FROM --platform=$BUILDPLATFORM node:22-alpine AS frontend
WORKDIR /src/frontend
COPY frontend/package.json frontend/package-lock.json ./
RUN npm ci
COPY frontend ./
RUN npm run build

# 构建阶段在构建机的原生架构上运行，通过 GOARCH 交叉编译，不需要 QEMU 模拟
FROM --platform=$BUILDPLATFORM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
COPY main.go ./
COPY internal ./internal
COPY --from=frontend /src/internal/server/web/static/react ./internal/server/web/static/react
ARG TARGETOS TARGETARCH
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags="-s -w" -o /out/my-navs . \
 && mkdir -p /out/data

# MariaDB 导出使用 Alpine 3.23 提供的 MariaDB 11.4 客户端。
FROM alpine:3.23
RUN apk add --no-cache ca-certificates mariadb-client tzdata
COPY --from=build /out/my-navs /my-navs
COPY --from=build --chown=65532:65532 /out/data /data
USER 65532:65532
ENV DATA_DIR=/data \
    PORT=8080 \
    GOMEMLIMIT=40MiB
EXPOSE 8080
VOLUME /data
HEALTHCHECK --interval=60s --timeout=5s --start-period=5s --retries=3 CMD ["/my-navs", "healthcheck"]
ENTRYPOINT ["/my-navs"]
