# Stage 1: Build React 19 frontend
FROM node:22-alpine AS web-builder
WORKDIR /src/web
COPY web/package.json web/package-lock.json* ./
RUN npm ci --no-audit --no-fund || npm install --no-audit --no-fund
COPY web/ ./
RUN npm run build

# Stage 2: Build Go 1.26 API & Worker binaries
FROM golang:1.26-alpine AS go-builder
WORKDIR /src/server
COPY server/go.mod server/go.sum ./
RUN go mod download
COPY server/ ./
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/drama-api ./cmd/drama-api \
 && CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/drama-worker ./cmd/drama-worker

# Stage 3: Minimal production runtime with FFmpeg & CJK fonts
FROM alpine:3.21
RUN apk add --no-cache ca-certificates tzdata ffmpeg font-noto-cjk \
 && adduser -D -u 10001 drama
WORKDIR /app
COPY --from=go-builder /out/drama-api /usr/local/bin/drama-api
COPY --from=go-builder /out/drama-worker /usr/local/bin/drama-worker
COPY --from=web-builder /src/web/dist /app/web-dist

USER drama
ENV API_ADDR=0.0.0.0:8080 \
    STATIC_DIST_DIR=/app/web-dist \
    FFMPEG_BIN=/usr/bin/ffmpeg \
    FFPROBE_BIN=/usr/bin/ffprobe \
    TZ=Asia/Shanghai

EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/drama-api"]
