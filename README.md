# CNC Mini-Games API

Standalone Pure Go 1.26 (`net/http` ServeMux, `pgx/v5`, `go-redis/v9`, SSE) authoritative multiplayer & solo-AI backend powering all 4 Code & Cafe mini-games:

- **Monopoly** (`monopoly`) — Official & House Rules, 40-tile Vietnam board, strategic AI, Official vs House leaderboard isolation
- **Gunny II HD** (`gunny`) — Solo PvP, Online PvP, & 3-Boss Co-op Raid, CTB delay system, per-viewer stealth projection, Mutual-KO draw support
- **UNO Studio-HD** (`uno`) — Classic, Party, & No Mercy modes, 108/168 card conservation, host-guarded round transitions
- **Exploding Kittens Studio-HD** (`kittens`) — Classic, Imploding, & Chaos modes, Nope reaction windows, strict Blind Curse enforcement

## Production Domains

- **API**: `https://api-mini-games.codeandcafe.com`
- **Web Arcade**: `https://mini-games.codeandcafe.com`

## Key Endpoints

- Health & probes: `GET /health`, `GET /health/ready`, `--healthcheck`, `--version`
- Rauthy OIDC SSO & Auth: `POST /api/users/login` (`POST /api/auth/login`), `GET /auth/rauthy` (`GET /auth/rauthy/login`), `GET /auth/rauthy/callback`, `GET /auth/sso-callback`, `GET /api/users/profile` (`GET /api/auth/me`), `GET|POST /auth/logout` (`POST /api/auth/logout`)
- Guest Session & Claim: `POST|GET|PATCH /api/minigames/guest-session`, `POST /api/minigames/guest-session/claim`
- Per-game rooms (`{game}` in `monopoly | gunny | uno | kittens`):
  - `GET|POST /api/minigames/{game}/rooms`
  - `GET /api/minigames/{game}/rooms/{id}`
  - `POST /api/minigames/{game}/rooms/{id}/{join,start,action,step-ai,leave,rematch}`
  - `GET /api/minigames/{game}/rooms/{id}/stream` (SSE emitting `connected`, `state_update`, `emote`, `rematch`, `resync`)
  - `GET /api/minigames/{game}/{leaderboard,history}`
- Every completed match runs `internal/minigame/verifier/` before persistence and attaches a canonical SHA-256 signed `verifiedResult` envelope (`schemaVersion: 1`) to finished room snapshots.

## Local Development

```bash
# Run isolated PostgreSQL 18 + Valkey 9 + Go API locally
docker compose -f docker-compose.local.yml up -d --build

# Or run Go tests & static binary directly
CGO_ENABLED=0 go test ./...
CGO_ENABLED=0 go build ./cmd/server
```

## Production Deployment (Coolify / GHCR)

`Dockerfile` builds a static non-root (`cncgames`) binary with zero required build arguments (`ARG CNC_RELEASE_TAG=local`).
In `NODE_ENV=production`, the server fails closed unless all required environment variables are explicitly provided (see `.env.example` and `docker-compose.yml`):

```dotenv
NODE_ENV=production
PORT=3001
HOST_NAME=0.0.0.0
DATABASE_URL=postgres://<user>:<password>@<host>:5432/cnc_mini_games
ACCESS_TOKEN_SECRET=<shared-codeandcafe-jwt-secret>
SESSION_SECRET=<strong-session-secret>
CORS_ORIGIN=https://mini-games.codeandcafe.com
APP_URL=https://mini-games.codeandcafe.com
BACKEND_URL=https://api-mini-games.codeandcafe.com
```
