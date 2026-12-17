# Audio Converter

Telephony-grade audio conversion tool powered by **ffmpeg**. Converts audio files to formats compatible with PBX/telephony systems (BroadWorks, Asterisk, FreeSWITCH, CUCM, etc.).

## Features

- **Format Conversion** — 8kHz WAV (PCM), G.711 µ-law, G.711 A-law, G.722
- **Peak Normalization** — one linear gain so the output peak lands on the target, measured *after* downmix, resample and bandpass so it is accurate. Target is picked from the filename prefix (overridable per file in the UI):
  - `aa_` (Auto Attendant): -6 dB
  - `mbx_` (Mailbox Greeting): -6 dB
  - `moh_` (Hold Music): -20 dB
  - `bicom_` (Bicom Greeting): -12 dB
  - `yealink_` (Yealink Ringtone): -6 dB
- **Clean WAV output** — bare RIFF (fmt + data, no LIST/INFO metadata) for strict parsers such as Yealink phones
- **Preview** — A/B the original and converted audio in the browser before downloading
- **Bandpass Filter** — Telephony-grade (300Hz–3400Hz), adjustable
- **Bulk ZIP Upload** — Drop a ZIP in the UI (extracted in the browser), or POST it to `/api/convert/bulk` for a converted ZIP with log
- **Conversion Log** — Detailed per-file conversion results included in ZIP output

## Quick Start

### Docker (Recommended)

```bash
cp .env.example .env   # set TRUSTED_PROXIES to your Caddy server's IP
docker compose up -d --build
```

The container serves the app and API on `APP_PORT` (default `8080`). TLS is
handled by a reverse proxy you run separately — see
[`Caddyfile.example`](Caddyfile.example) for a ready-made Caddy site block.

### Environment Variables

| Variable | Default | Description |
|----------|---------|-------------|
| `BIND_ADDRESS` | `0.0.0.0` | Host interface the port is published on (`127.0.0.1` if the proxy is on the same host) |
| `APP_PORT` | `8080` | Host port to publish |
| `PROXY_HEADER` | `X-Forwarded-For` | Header the proxy puts the client IP in |
| `TRUSTED_PROXIES` | `private` | IPs/CIDRs allowed to set `PROXY_HEADER` (`private` = loopback + private ranges, `none` = ignore it) |
| `MAX_UPLOAD_MB` | `200` | Maximum upload size in MB |
| `MAX_CONCURRENT_JOBS` | _(CPU count)_ | Max ffmpeg processes running at once, server-wide |
| `FFMPEG_TIMEOUT_SEC` | `300` | Kill a single ffmpeg run after this long |
| `CONVERSIONS_DIR` | `./conversions` | Directory for temporary job files |
| `EASTER_EGG_IPS` | _(empty)_ | Comma-separated IPs for easter egg mode |

### Development

**Backend:**
```bash
cd backend
go run .
```

**Frontend:**
```bash
cd frontend
npm install
npm run dev
```

Frontend dev server runs on `http://localhost:5173` with API proxy to `http://localhost:8080`.

## API

| Endpoint | Method | Description |
|----------|--------|-------------|
| `/api/health` | GET | Health check |
| `/api/formats` | GET | List available output formats |
| `/api/prefixes` | GET | List file prefix configurations |
| `/api/config` | GET | Upload limit, formats and prefixes in one call |
| `/api/convert` | POST | Convert single audio file |
| `/api/convert/bulk` | POST | Convert ZIP of audio files |
| `/api/session` | GET | Session flags (easter egg check) |

### POST /api/convert

Multipart form fields:
- `file` — Audio file
- `format` — Output format (`wav-pcm`, `wav-ulaw`, `wav-alaw`, `g722`)
- `normalize` — Enable normalization (`true`/`false`)
- `preset` — Optional. A prefix key (e.g. `moh_`) to force that preset's level, or `custom` to use `target_db` as sent. When omitted, a recognised filename prefix wins over `target_db`.
- `target_db` — Peak target in dB, -60 to below 0 (default: -6)
- `bandpass` — Enable bandpass filter (`true`/`false`)
- `bandpass_low` — Highpass cutoff in Hz (default: 300)
- `bandpass_high` — Lowpass cutoff in Hz (default: 3400)

### POST /api/convert/bulk

Same form fields as above, but `file` must be a `.zip` archive containing audio files.

Returns a ZIP with converted files and `conversion_log.txt`.

## Tech Stack

- **Backend**: Go (standard library + ffmpeg CLI)
- **Frontend**: Vue 3 + Vite
- **Audio**: ffmpeg
- **Reverse Proxy / SSL**: external (example Caddy config included)
- **Deployment**: Docker Compose (Alpine + ffmpeg)
