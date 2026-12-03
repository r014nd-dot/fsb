FROM alpine:latest
RUN apk add --no-cache ca-certificates supervisor && \
    wget -q https://github.com/cloudflare/cloudflared/releases/latest/download/cloudflared-linux-amd64 -O /usr/local/bin/cloudflared && \
    chmod +x /usr/local/bin/cloudflared
WORKDIR /app
COPY fsb .
COPY fsb.env .
COPY start.sh .
RUN chmod +x fsb start.sh
EXPOSE 8082
ENTRYPOINT ["./start.sh"]
