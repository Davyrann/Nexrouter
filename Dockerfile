# Stage 1: Build Vue 3 + Vite SPA
FROM --platform=$BUILDPLATFORM node:22-alpine AS frontend
WORKDIR /src/web

COPY web/package.json web/package-lock.json ./
RUN npm ci

COPY web/ ./
RUN npm run build

# Stage 2: Build pure-Go Nexroute binary with embedded web/dist
FROM --platform=$BUILDPLATFORM golang:1.26-alpine AS backend
WORKDIR /src

ARG TARGETOS=linux
ARG TARGETARCH=amd64
ARG VERSION=0.1.0

COPY go.mod go.sum ./
RUN go mod download

COPY cmd/ ./cmd/
COPY internal/ ./internal/
COPY --from=frontend /src/web/dist ./internal/web/dist/

RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} \
    go build -trimpath -ldflags="-s -w" -o /out/nexroute ./cmd/nexroute

# Stage 3: Minimal runtime image
FROM alpine:3.21
RUN apk add --no-cache ca-certificates tzdata \
    && addgroup -S nexroute \
    && adduser -S -G nexroute nexroute \
    && mkdir -p /data \
    && chown -R nexroute:nexroute /data

WORKDIR /app
COPY --from=backend /out/nexroute /usr/local/bin/nexroute

ENV HOST=0.0.0.0 \
    PORT=20128 \
    DATA_DIR=/data

EXPOSE 20128
VOLUME ["/data"]

USER nexroute

HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
  CMD wget -q --spider http://127.0.0.1:20128/api/health || exit 1

ENTRYPOINT ["/usr/local/bin/nexroute"]
