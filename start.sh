#!/bin/sh
# Startup script: launch cloudflared, capture tunnel URL, write to host file, then start fsb

set -e

HOST_FILE="/app/host"
rm -f "$HOST_FILE"
FSB_ENV="/app/fsb.env"

if [ ! -f "$FSB_ENV" ]; then
    echo "ERROR: $FSB_ENV not found; mount it with -v \"\$PWD/fsb.env:/app/fsb.env\""
    exit 1
fi

# Start cloudflared in background, capture its output
cloudflared tunnel --no-autoupdate --url http://localhost:8082 > /tmp/cloudflared.log 2>&1 &
CLOUDFLARED_PID=$!

# Wait for tunnel URL to appear in logs (max 30 seconds)
echo "Waiting for Cloudflare tunnel URL..."
for i in $(seq 1 30); do
    if grep -q "https://.*\.trycloudflare\.com" /tmp/cloudflared.log; then
        TUNNEL_URL=$(grep -o "https://[^ ]*\.trycloudflare\.com" /tmp/cloudflared.log | head -1)
        echo "Found tunnel: $TUNNEL_URL"
        echo "$TUNNEL_URL" > "$HOST_FILE"
        break
    fi
    sleep 1
done

if [ ! -f "$HOST_FILE" ]; then
    echo "ERROR: Failed to get tunnel URL from cloudflared"
    cat /tmp/cloudflared.log
    exit 1
fi

# Read the tunnel URL and update HOST in fsb.env (replace existing line)
export HOST=$(cat "$HOST_FILE")
# Rewrite in place (no sed -i): a bind-mounted file can't be replaced via rename
ENV_CONTENT=$(grep -v "^HOST=" "$FSB_ENV" || true)
printf '%s\nHOST=%s\n' "$ENV_CONTENT" "$HOST" > "$FSB_ENV"

# Start fsb
exec ./fsb run