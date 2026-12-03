FROM alpine:3.20
ARG TARGETARCH
RUN apk add --no-cache ca-certificates && \
    wget -q https://github.com/cloudflare/cloudflared/releases/latest/download/cloudflared-linux-${TARGETARCH} -O /usr/local/bin/cloudflared && \
    chmod +x /usr/local/bin/cloudflared
WORKDIR /app
COPY fsb fsb.env start.sh ./
RUN chmod +x fsb start.sh
EXPOSE 8082
ENTRYPOINT ["./start.sh"]
