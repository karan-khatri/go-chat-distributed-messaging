FROM golang:1.25-alpine AS builder

WORKDIR /app

# Copy go mod files
COPY services/auth-service/go.mod services/auth-service/go.sum ./
COPY shared /shared
RUN go mod download

# Copy source code
COPY services/auth-service/ .

# Build the application
RUN CGO_ENABLED=0 GOOS=linux go build -o auth-service cmd/main.go

# Final stage
FROM alpine:latest

RUN apk --no-cache add ca-certificates

WORKDIR /root/

# Copy the binary from builder
COPY --from=builder /app/auth-service .

EXPOSE 8081

CMD ["./auth-service"]
