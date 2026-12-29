FROM golang:1.22-alpine AS builder

WORKDIR /src
COPY go.mod ./
COPY . .

# 支持多架构交叉编译（由 buildx 自动注入 TARGETOS / TARGETARCH）
ARG TARGETOS=linux
ARG TARGETARCH=amd64
RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} \
    go build -trimpath -ldflags="-s -w" -o /out/connpulse .

FROM alpine:3.20

RUN apk add --no-cache ca-certificates tzdata curl

WORKDIR /app
COPY --from=builder /out/connpulse /usr/local/bin/connpulse

# 构建时可选自动内置 ip2region v2 离线库（默认开启，离线环境可传 --build-arg DOWNLOAD_XDB=false）
ARG DOWNLOAD_XDB=true
RUN if [ "$DOWNLOAD_XDB" = "true" ]; then \
      curl -fsSL --retry 3 -o /app/ip2region.xdb \
        "https://raw.githubusercontent.com/lionsoul2014/ip2region/master/data/ip2region.xdb" \
      || echo "警告：构建阶段下载 ip2region.xdb 失败，运行时仍可通过挂载或在线补全工作"; \
    fi

ENV CONNPULSE_LISTEN=":8080" \
    CONNPULSE_XDB_PATH="/app/ip2region.xdb" \
    CONNPULSE_GEO_ONLINE="true" \
    CONNPULSE_INTERVAL="1s" \
    TZ="Asia/Shanghai"

EXPOSE 8080

HEALTHCHECK --interval=30s --timeout=3s --start-period=5s --retries=3 \
  CMD curl -fsS http://127.0.0.1:8080/healthz || exit 1

ENTRYPOINT ["connpulse"]
