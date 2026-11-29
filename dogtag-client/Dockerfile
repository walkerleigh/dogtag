FROM alpine:3.20

RUN apk add --no-cache bash curl jq iproute2 procps tzdata

COPY report.sh /usr/local/bin/report.sh
RUN sed -i 's/\r$//' /usr/local/bin/report.sh && chmod +x /usr/local/bin/report.sh

ENTRYPOINT ["/usr/local/bin/report.sh"]