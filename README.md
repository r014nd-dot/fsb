# fsb

Telegram file stream bot. Send the bot a file, video, audio or photo and it replies with an HTTP link that streams it (with Range/seek support), with no file size limit beyond Telegram's own.

The bot copies each file into `LOG_CHANNEL` and serves `GET /stream/<message id>?hash=<hash>` by downloading 1 MiB chunks over MTProto on demand. `?d=true` makes the browser download instead of play. `GET /` returns a JSON status.

## Build and run

1. Create `fsb.env` from the example and fill in your values (it is mounted at runtime and never baked into the image):

   ```sh
   cp ex.fsb.env fsb.env
   ```

2. Build and run:

   ```sh
   docker build -t fsb .
   docker run -d --name fsb --restart unless-stopped -p 8082:8082 \
     -v "$PWD/fsb.env:/app/fsb.env" fsb
   ```

   For `arm64`: `docker buildx build --platform linux/arm64 -t fsb .`

`start.sh` opens a Cloudflare quick tunnel and writes its URL to `HOST` in `fsb.env` before starting `fsb`. `fsb.env`, the `fsb` binary, `*.session`, `host` and logs are git-ignored.

### Prebuilt binaries

Static binaries for Linux (amd64, arm64, armv7), Windows and macOS are on the [Releases](https://github.com/v1kt0r-ux/fsb/releases) page. Run `./fsb-<version>-<os>-<arch> run`. New releases are built by the manually triggered **Release** workflow (Actions → Release → Run workflow, enter a tag such as `v0.2.0`).

### Without Docker

Requires Go 1.26+:

```sh
go build -o fsb .
./fsb run              # reads ./fsb.env; --config <file> and --port <n> override
```

## Configuration

Values come from `fsb.env`; environment variables of the same name override them.

| Key | Default | Description |
| --- | --- | --- |
| `API_ID`, `API_HASH` | required | From https://my.telegram.org → API development tools |
| `BOT_TOKEN` | required | From [@BotFather](https://t.me/BotFather) |
| `LOG_CHANNEL` | required | ID of a channel where the bot is an admin, e.g. `-1001234567890` |
| `HOST` | | Public base URL used in links. Empty: `http://<public IP>:PORT` if `USE_PUBLIC_IP=true`, else `http://localhost:PORT` |
| `PORT` | `8080` | HTTP port (the Docker image expects `8082`) |
| `HASH_LENGTH` | `6` | Length of the link hash (4-64) |
| `USE_PUBLIC_IP` | `false` | See `HOST` |
| `USE_SESSION_FILE` | `true` | Keep the Telegram session in `SESSION_FILE` instead of memory |
| `SESSION_FILE` | `fsb.session` | Session path; mount a volume there to keep it across container recreation |
| `STREAM_CONCURRENCY` | `4` | Max simultaneous streams; extra requests wait up to `STREAM_TIMEOUT_SEC`, then get 503 |
| `STREAM_BUFFER_COUNT` | `8` | 1 MiB chunks prefetched per stream |
| `STREAM_TIMEOUT_SEC` | `30` | Timeout per chunk request |
| `STREAM_MAX_RETRIES` | `3` | Retries per failed chunk |
| `DEV` | `false` | Debug logging |

## Development

```sh
go test ./...
```
