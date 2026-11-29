FROM golang:1.27-alpine AS builder
WORKDIR /src
COPY go.mod main.go ./
RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w" -o /node-status .

FROM alpine:3.20
RUN apk add --no-cache tzdata
COPY --from=builder /node-status /usr/local/bin/node-status
VOLUME /data
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/node-status"]