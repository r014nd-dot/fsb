# fsb

## Build and run

1. Place the `fsb` binary in the repo root.
2. Create `fsb.env` from the example and fill in your values (it is mounted at runtime and never baked into the image):

   ```sh
   cp ex.fsb.env fsb.env
   ```

3. Build and run:

   ```sh
   docker build -t fsb .
   docker run -d --name fsb -p 8082:8082 \
     -v "$PWD/fsb.env:/app/fsb.env" fsb
   ```

`start.sh` opens a Cloudflare quick tunnel and writes its URL to `HOST` in `fsb.env` before starting `fsb`. `fsb.env`, the `fsb` binary, `host` and logs are git-ignored.
