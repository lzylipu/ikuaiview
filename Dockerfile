FROM golang:1.24-alpine AS backend-build
ARG VERSION=dev
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ ./cmd/
COPY internal/ ./internal/
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath \
      -ldflags="-s -w -X github.com/lzylipu/ikuaiview/internal/version.Version=${VERSION}" \
      -o /out/ikuaiview ./cmd/ikuaiview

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
