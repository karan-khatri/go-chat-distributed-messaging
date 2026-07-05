FROM golang:1.25-alpine AS builder
WORKDIR /app
COPY services/notification-service/go.mod services/notification-service/go.sum* ./
COPY shared /shared
RUN go mod download
COPY services/notification-service/ .
RUN CGO_ENABLED=0 GOOS=linux go build -o notification-service cmd/main.go

FROM alpine:latest
RUN apk --no-cache add ca-certificates
WORKDIR /root/
COPY --from=builder /app/notification-service .
EXPOSE 8084
CMD ["./notification-service"]
