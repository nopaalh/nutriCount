# syntax=docker/dockerfile:1

FROM golang:1.26-alpine AS builder
WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY cmd ./cmd
COPY internal ./internal
COPY database/migrations ./database/migrations
COPY database/seeds ./database/seeds

RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/api ./cmd/api \
 && CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/import-tkpi ./cmd/import-tkpi \
 && CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/db-init ./cmd/db-init

FROM alpine:3.21 AS runtime
RUN apk add --no-cache ca-certificates \
 && addgroup -g 10001 -S appgroup \
 && adduser -u 10001 -S -G appgroup -H -s /sbin/nologin appuser

WORKDIR /app
COPY --from=builder /out/api /usr/local/bin/api
COPY --from=builder /out/import-tkpi /usr/local/bin/import-tkpi
COPY --from=builder /out/db-init /usr/local/bin/db-init
COPY --from=builder /src/database/migrations /app/database/migrations
COPY --from=builder /src/database/seeds /app/database/seeds

USER 10001:10001
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/api"]
