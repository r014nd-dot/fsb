# Build stage runs natively and cross-compiles, so multi-arch builds need no emulation.
FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS build
ARG TARGETOS TARGETARCH
ARG VERSION=dev
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
      go build -trimpath -ldflags="-s -w -X main.version=$VERSION" -o /out/fsb . && \
    wget -q https://github.com/cloudflare/cloudflared/releases/latest/download/cloudflared-linux-${TARGETARCH} -O /out/cloudflared && \
    chmod +x /out/cloudflared

FROM alpine:3.20
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=build /out/cloudflared /usr/local/bin/cloudflared
WORKDIR /app
COPY --from=build /out/fsb ./fsb
COPY --chmod=755 start.sh ./
EXPOSE 8082
ENTRYPOINT ["./start.sh"]
