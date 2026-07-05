FROM golang:1.25-alpine AS builder

WORKDIR /app

COPY services/api-gateway/go.mod services/api-gateway/go.sum ./
COPY shared /shared
RUN go mod download

COPY services/api-gateway/ .

RUN CGO_ENABLED=0 GOOS=linux go build -o api-gateway cmd/main.go

FROM alpine:latest

RUN apk --no-cache add ca-certificates

WORKDIR /root/

COPY --from=builder /app/api-gateway .

EXPOSE 8080

CMD ["./api-gateway"]
