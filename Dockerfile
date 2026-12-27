FROM golang:1.26-alpine AS builder

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
    go build -trimpath -ldflags="-s -w" -o /out/reattempt-server ./cmd/server

FROM alpine:3.21

RUN apk add --no-cache ca-certificates tzdata \
    && adduser -D -H -u 10001 appuser

WORKDIR /app

COPY --from=builder /out/reattempt-server /app/reattempt-server
COPY --from=builder /src/internal/store/migrations /app/internal/store/migrations

USER appuser

EXPOSE 8080
CMD ["/app/reattempt-server"]
