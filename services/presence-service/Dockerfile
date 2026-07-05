FROM golang:1.25-alpine AS builder
WORKDIR /app
COPY services/presence-service/go.mod services/presence-service/go.sum* ./
COPY shared /shared
RUN go mod download
COPY services/presence-service/ .
RUN CGO_ENABLED=0 GOOS=linux go build -o presence-service cmd/main.go

FROM alpine:latest
RUN apk --no-cache add ca-certificates
WORKDIR /root/
COPY --from=builder /app/presence-service .
EXPOSE 8085
CMD ["./presence-service"]
