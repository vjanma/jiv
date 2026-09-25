# jiv — customer-hosted ledger server (C-6, WS6.4).
#
# Boot modes, selected by environment (documented in README.md):
#   default            local single-user mode over SQLite
#   JIV_DATABASE_URL   hosted mode over Postgres (schema per tenant)
#
# The served surfaces are exactly the frozen contract's
# (contracts/http/openapi.yaml) plus health/readiness.

FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/jiv ./cmd/jiv

FROM alpine:3.20
# wget is busybox's, present in the base image — the healthcheck needs no
# extra package; the ledger needs no other runtime dependency.
RUN adduser -D -H -u 1000 jiv
COPY --from=build /out/jiv /usr/local/bin/jiv
USER jiv
WORKDIR /data
EXPOSE 8080
ENV JIV_ADDR=0.0.0.0:8080
HEALTHCHECK --interval=30s --timeout=3s --start-period=5s --retries=3 \
  CMD ["wget", "-q", "-O", "/dev/null", "http://127.0.0.1:8080/healthz"]
ENTRYPOINT ["/usr/local/bin/jiv", "serve"]
