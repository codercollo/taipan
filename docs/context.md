# Taipan system context

This document is a handoff snapshot of the Taipan repository as of 2026-12-02. It describes what is implemented, how the local system runs, what has been verified, and what remains.

## Product shape

Taipan is a multi-tenant Telegram content monetization service. It accepts viewer payments, posts money through an append-only ledger, grants entitlements, archives creator media in object storage, and exposes Telegram/web delivery paths.

The code is Go with PostgreSQL. The main runtime is split into an API process and a worker process. PostgreSQL is the source of truth for payments, ledger entries, entitlements, assets, jobs, outbox events, and Telegram bot registration.

## Implemented milestones

### Money and ledger

- Core schema and migrations `001` through `007`.
- Append-only ledger posting service with balanced-entry validation, idempotency, account balances, and DB integrity protections.
- Payment collection and confirmation flow behind the provider interface.
- PayHero provider integration and webhook parsing.
- Success, pending, and failed fake-provider scenarios.
- Configurable clearing, creator liability, and revenue accounts.
- Configurable platform fee in basis points.
- Payment storno/reversal flow with mirror ledger entries and idempotency.
- Entitlement creation from the outbox after settlement.
- Entitlement revocation after storno.
- Payout state machine with success/failure provider scenarios and hold restoration.

### Local development tools

The `devtools` build tag provides:

- Fake clock.
- Fake payment provider.
- Fake Telegram recorder.
- Database seeder.
- Payment, payout, storno, webhook, replay, inspection, and fault helpers.

Typical seed command:

```bash
export DATABASE_URL="postgres://taipan:dev_only_password@localhost:5433/taipan_dev?sslmode=disable"
export MIGRATIONS_DIR="migrations"
go run -tags devtools ./cmd/taipan-dev seed
```

The development seed creates known tenant/viewer/account IDs. The default ledger IDs are `1001` clearing, `1002` creator liability, and `1003` Taipan revenue.

### Content and object storage

- Asset archive schema and processing jobs in migrations `008` and `009`.
- Provider-neutral `BlobStore` abstraction.
- Local filesystem storage.
- S3-compatible storage, including MinIO/RustFS and R2-style endpoints.
- The storage boundary can be replaced with AWS S3, GCP-backed S3-compatible storage, Azure Blob, or another adapter without changing services.
- SHA-256 and size validation.
- Upload cap: `2,000,000,000` bytes.
- Worker processing and retry state.
- Image preview generation.
- Video preview generation through ffmpeg.
- Signed delivery URLs with entitlement checks.
- Separate public object-storage endpoint support for Docker-host access.

Upload endpoint:

```text
POST /content/upload
```

Signed delivery endpoint:

```text
GET /content/{asset_id}/url?viewer_id={viewer_id}&preview=true
```

### Telegram integration

- Migration `010` stores Telegram file references on assets.
- Migration `011` maps a Telegram bot ID to a tenant and owner.
- Real Telegram Bot API client supports `getFile`, file download, `sendMessage`, `editMessageText`, `answerCallbackQuery`, and `setMyCommands`.
- Telegram webhook route:

```text
POST /webhooks/telegram/{bot_id}
```

- Secret-token validation through `X-Telegram-Bot-Api-Secret-Token`.
- Documents and photos are archived immediately, then processed asynchronously by the asset worker.
- Bot-specific Telegram `file_id` values are persisted with the archived asset.
- Bot menu commands are registered at API startup.
- Current conversational commands and intents:
  - `/start`
  - `/help`
  - `/pricing`, `pricing`, `prices`, `plans`, `cost`
  - `/support`, `support`, `human`
  - `/account`, `account`, `me`, `profile`
  - `/get_started`, `begin`, `join`
  - `/how_it_works`
  - `/back`, `menu`, `home`
- `/start pricing` and deep-link payloads such as `?start=pricing` route to pricing.
- Plain text, slash commands, deep-link payloads, and callback data use the same intent normalizer.
- Main menus use inline keyboards.
- Callback queries are acknowledged immediately and existing menu messages are edited in place.
- Unknown text receives a helpful fallback with quick-action buttons instead of a dead-end error.

Current bot command implementation lives in:

```text
internal/transport/bot/dispatcher.go
internal/transport/bot/messages.go
internal/transport/http/telegram.go
internal/infra/telegram/botapi.go
```

## Local services

Development Compose runs:

- `postgres-dev`: PostgreSQL, host port `5433`.
- `minio`: RustFS/MinIO-compatible object storage, host ports `9000` and `9001`.
- `app`: Taipan API, host port `8080`.
- `worker`: outbox and asset processing worker.

Start the application after changing Go code:

```bash
docker compose up -d --build app worker
```

Health check:

```bash
curl http://localhost:8080/healthz
```

Useful status/log commands:

```bash
docker compose ps
docker compose logs app --tail=100
docker compose logs worker --tail=100
```

The Dockerfile uses BuildKit module and Go build caches. The first build can be slow while downloading dependencies; later builds should reuse the cache.

## Telegram cloud webhook setup

For the official hosted Bot API, the app container must receive:

```text
TELEGRAM_API_URL=https://api.telegram.org
TELEGRAM_BOT_TOKEN=<token>
TELEGRAM_WEBHOOK_SECRET=<secret>
```

Register the bot in PostgreSQL using its numeric Telegram bot ID:

```sql
INSERT INTO telegram_bots(id, tenant_id, owner_id)
VALUES ('<bot_id>', '<tenant_uuid>', '<owner_uuid>')
ON CONFLICT (id) DO UPDATE
SET tenant_id = EXCLUDED.tenant_id,
    owner_id = EXCLUDED.owner_id,
    disabled_at = NULL;
```

For a Cloudflare quick tunnel:

```bash
cloudflared tunnel --url http://localhost:8080
```

Then register:

```bash
curl -X POST \
  "https://api.telegram.org/bot${TELEGRAM_BOT_TOKEN}/setWebhook" \
  -d "url=${TUNNEL_URL}/webhooks/telegram/${BOT_ID}" \
  -d "secret_token=${TELEGRAM_WEBHOOK_SECRET}"
```

Inspect delivery state:

```bash
curl -s "https://api.telegram.org/bot${TELEGRAM_BOT_TOKEN}/getWebhookInfo"
```

`pending_update_count: 0` means Telegram has no queued updates. A historical `last_error_message` can remain visible after the webhook recovers.

## Environment and security

Use `.env.dev.example` as the safe template and keep actual credentials in an ignored local `.env` or shell environment. Never commit bot tokens, Telegram API hashes, webhook secrets, provider keys, or production storage credentials.

If a real token or secret has been exposed, rotate it before using the repository outside the local machine.

For cloud Telegram use, explicitly export the API URL before Compose if the local Bot API default is being selected:

```bash
export TELEGRAM_API_URL=https://api.telegram.org
docker compose up -d app worker
```

The self-hosted local Telegram Bot API is part of the deployment Compose design and requires Telegram `api_id` and `api_hash`. It is needed for the larger local-mode Telegram file limits described in `spec.md`; it is not required for the current cloud Bot API smoke tests.

## Tests

Run the complete suite:

```bash
go test ./...
```

If the Windows Go build cache reports access-denied errors, use a fresh cache and serialized package execution:

```powershell
$env:GOCACHE = "$env:TEMP\taipan-gocache"
go test -p 1 -count=1 ./...
```

Important focused coverage includes:

- Ledger balancing, idempotency, storno, and integrity tests.
- Billing and payout scenarios.
- Telegram file download and outbound API request tests.
- Telegram intent alias and deep-link tests.
- Webhook command, callback, secret, document, and photo tests.
- Content delivery and entitlement tests.

## Current limitations

- Pricing screens are conversational UI scaffolding; they are not yet backed by persisted plans or real checkout selection.
- `/account`, `/support`, and `/get_started` currently provide guided screens, not complete tenant/viewer workflows.
- The content webhook archives media, but it does not yet expose a full creator post/publish workflow.
- NOWPayments is present as a package placeholder but is not wired into the complete billing flow.
- Plan tables, creator price plans, coupons, price snapshots, renewals, and `/pricing` persistence from §13 remain to be implemented.
- Reconciliation, reminders, referral credits, and the full backup/restore drill remain outstanding.
- The current Telegram handler is a single-bot application process; tenant bot registration is persisted, but per-bot token management and a multi-token outbound registry are future work.
- The quick Cloudflare tunnel URL changes when the tunnel restarts and should not be treated as production infrastructure.

## Recommended next implementation order

1. Add persisted plans and price plans from §13, including price snapshots and coupons.
2. Connect the `/pricing` intent to real plan data and checkout buttons.
3. Add viewer payment selection and entitlement-aware account screens.
4. Complete NOWPayments integration behind the existing provider interface.
5. Add Telegram outbound bot-token registry for true multi-tenant bot operation.
6. Implement reconciliation, reminders, referral credits, backups, and restore verification before production money movement.
