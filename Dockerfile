FROM golang:1.27-alpine AS backend-build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ ./cmd/
COPY internal/ ./internal/
COPY VERSION ./VERSION
# 版本号以仓库根目录的 VERSION 文件为准，构建时直接写进源码，
# 不依赖 -ldflags/-X（BuildKit 的层缓存会让人误以为参数过期）。
RUN V=$(tr -d ' \r\n' < VERSION) \
 && printf 'package version\n\n// Version is written by the Docker build from the VERSION file.\nconst Version = "%s"\n' "$V" > internal/version/version.go \
 && CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/ikuaiview ./cmd/ikuaiview

FROM alpine:3.21
LABEL org.opencontainers.image.title="iKuaiView" \
      org.opencontainers.image.description="Self-contained iKuai collector, SQLite storage and Vue dashboard" \
      org.opencontainers.image.source="https://github.com/lzylipu/ikuaiview" \
      org.opencontainers.image.licenses="MIT"
WORKDIR /app
RUN apk add --no-cache ca-certificates tzdata && mkdir -p /data
COPY --from=backend-build /out/ikuaiview /usr/local/bin/ikuaiview
COPY dist ./dist
# 默认值全部内置：不传任何环境变量也能启动，之后在 /admin 里配置爱快连接。
ENV IKUAI_PORT=3000 TZ=Asia/Shanghai IKUAIVIEW_DATA_DIR=/data IKUAIVIEW_ASSET_DIR=./dist
EXPOSE 3000
VOLUME ["/data"]
HEALTHCHECK --interval=30s --timeout=3s --start-period=10s --retries=3 \
  CMD wget -q -O /dev/null http://127.0.0.1:3000/api/health || exit 1
ENTRYPOINT ["/usr/local/bin/ikuaiview"]
