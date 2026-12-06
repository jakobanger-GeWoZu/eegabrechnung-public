FROM golang:1.26-alpine AS builder
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN go build -o server ./cmd/server && go build -o apikey ./cmd/apikey && go build -o echtzeit-testdaten ./cmd/echtzeit-testdaten

FROM alpine:3.22
WORKDIR /app
COPY --from=builder /app/server .
COPY --from=builder /app/apikey .
COPY --from=builder /app/echtzeit-testdaten .
COPY --from=builder /app/internal/db/migrations ./internal/db/migrations
CMD ["./server"]
