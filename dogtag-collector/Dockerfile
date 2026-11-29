FROM golang:1.27-alpine AS builder
WORKDIR /src
COPY go.mod main.go ./
RUN go get github.com/skip2/go-qrcode && go mod tidy && CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w" -o /dogtag-collector .

FROM alpine:3.20
RUN apk add --no-cache tzdata
COPY --from=builder /dogtag-collector /usr/local/bin/dogtag-collector
VOLUME /data
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/dogtag-collector"]