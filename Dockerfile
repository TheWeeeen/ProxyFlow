FROM node:24-alpine AS dashboard
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY web/ ./
RUN npm run build

FROM golang:1.27.4-alpine AS compiler
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ ./cmd/
COPY internal/ ./internal/
COPY web/assets.go ./web/assets.go
COPY --from=dashboard /src/web/dist/ ./web/dist/
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/proxyflow ./cmd/proxyflow

FROM alpine:3.23
RUN apk add --no-cache ca-certificates && addgroup -S proxyflow && adduser -S -D -H -G proxyflow -u 10001 proxyflow \
    && mkdir /var/lib/proxyflow && chown 10001 /var/lib/proxyflow && chmod 700 /var/lib/proxyflow
COPY --from=compiler /out/proxyflow /usr/local/bin/proxyflow
USER 10001
ENV PROXYFLOW_DIR=/var/lib/proxyflow
VOLUME ["/var/lib/proxyflow"]
HEALTHCHECK --interval=20s --timeout=3s CMD proxyflow --json status | grep -q '"healthy":true'
ENTRYPOINT ["proxyflow"]
CMD ["run"]
