FROM golang:1.25-alpine AS builder
WORKDIR /app
COPY services/user-service/go.mod services/user-service/go.sum ./
COPY shared /shared
RUN go mod download
COPY services/user-service/ .
RUN CGO_ENABLED=0 GOOS=linux go build -o user-service cmd/main.go

FROM alpine:latest
RUN apk --no-cache add ca-certificates
WORKDIR /root/
COPY --from=builder /app/user-service .
EXPOSE 8082
CMD ["./user-service"]
