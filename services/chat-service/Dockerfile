FROM golang:1.25-alpine AS builder
WORKDIR /app
COPY services/chat-service/go.mod services/chat-service/go.sum* ./
COPY shared /shared
RUN go mod download
COPY services/chat-service/ .
RUN CGO_ENABLED=0 GOOS=linux go build -o chat-service ./cmd/main.go

FROM alpine:latest
RUN apk --no-cache add ca-certificates
WORKDIR /root/
COPY --from=builder /app/chat-service .
EXPOSE 8083
CMD ["./chat-service"]
