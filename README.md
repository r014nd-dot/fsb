# fsb

Telegram file stream bot. Send it a file and it replies with a streamable HTTP link — Range/seek supported, no size limit beyond Telegram's own. Each file is copied into `LOG_CHANNEL` and served in 1 MiB chunks over MTProto on demand, so nothing is downloaded up front.

## Run

1. `cp ex.fsb.env fsb.env`, then fill in the required keys.
2. `docker build -t fsb .` and:

```sh
docker run -d --name fsb --restart unless-stopped -p 8082:8082 \
  -v "$PWD/fsb.env:/app/fsb.env" fsb
```

For arm64: `docker buildx build --platform linux/arm64 -t fsb .`

`start.sh` opens a Cloudflare quick tunnel, writes the URL to `HOST`, and starts the bot. Static binaries for Linux (amd64, arm64, armv7), Windows and macOS are on the [Releases](https://github.com/v1kt0r-ux/fsb/releases) page — run `./fsb-<version>-<os>-<arch> run`. Releases are cut by hand: Actions → Release → Run workflow → tag such as `v0.2.0`.

## Endpoints

- `GET /stream/<message id>?hash=<hash>` — stream. Add `&d=true` to force a download.
- `GET /` — JSON status.

## Config

`fsb.env` is mounted at runtime and never baked into the image. Env vars of the same name win.

**Required:** `API_ID`, `API_HASH` (from https://my.telegram.org → API development tools), `BOT_TOKEN` (from [@BotFather](https://t.me/BotFather)), `LOG_CHANNEL` (a channel where the bot is admin, e.g. `-1001234567890`).

**Optional:**

| Key | Default | |
| --- | --- | --- |
| `HOST` | | Public base URL in links. Empty: `http://localhost:PORT`, or the public IP when `USE_PUBLIC_IP=true` |
| `PORT` | `8080` | The Docker image expects `8082` |
| `HASH_LENGTH` | `6` | 4–64 |
| `USE_SESSION_FILE` / `SESSION_FILE` | `true` / `fsb.session` | Keep the session on disk; mount a volume to survive container re-creation |
| `STREAM_CONCURRENCY` | `4` | Max simultaneous streams; extras wait `STREAM_TIMEOUT_SEC`, then 503 |
| `STREAM_BUFFER_COUNT` | `8` | 1 MiB chunks prefetched per stream |
| `STREAM_TIMEOUT_SEC` / `STREAM_MAX_RETRIES` | `30` / `3` | Per chunk |
| `DEV` | `false` | Debug logging |

`fsb.env`, the `fsb` binary, `*.session`, `host` and logs are git-ignored.
