# <img src="assets/taipan.svg" alt="Taipan" width="72" align="center" /> Taipan

> [!WARNING]
> Taipan and several of its features are in heavy development. We are actively refining our core concepts, ledger design, and specifications, and will likely introduce major breaking changes prior to a stable release.

**Turn a Telegram bot into a paid content storefront. Taipan runs multi-tenant creator bots, collects payments over M-Pesa and crypto, records every shilling in an append-only ledger, and pays creators out, at scale.**

## What it does

- **Creator bots.** Each creator connects their own Telegram bot. Taipan provisions the webhook, serves viewers, and gives the creator an admin menu (`/post`, `/pricing`, payouts, stats).
- **Flexible pricing.** Subscriptions, tiers, pay-per-drop, free previews, coupons and first-period discounts, all configured by the creator inside their bot.
- **Payments behind one interface.** PayHero Kenya (M-Pesa STK, Till, Paybill, banks, cards) as the primary rail, Paystack Kenya as fallback, and NOWPayments for USDT/USDC.
- **Ledger as the source of truth.** Double-entry, append-only, enforced in Postgres itself. Balances are a projection and are never written directly.
- **Storno, not delete.** Refunds, chargebacks and mistakes are compensating entries that fire events: access is revoked, tokens are invalidated, payouts are restored.
- **Payouts with holds.** Funds are reserved before money leaves, and a failed payout is stormed back to the creator's balance.
- **Cheap content delivery.** Telegram `file_id` for delivery, S3-compatible object storage (Cloudflare R2) for the archive, Postgres for metadata only.
- **Recoverable by design.** Continuous WAL archiving, encrypted off-site backups, hash-chained ledger exports and scheduled restore drills.

## How money moves

```mermaid
flowchart LR
    V[Viewer pays] --> P[Payments<br/>provider webhooks]
    P -->|verified + status check| L[(Ledger<br/>append-only)]
    L -->|outbox: payment.settled| E[Entitlements<br/>grant access]
    L -->|creator balance| O[Payouts<br/>hold, send, settle]
    L -.->|outbox: ledger.storno| R[Revoke access,<br/>notify, restore funds]
```

Each stage talks to the next only through database rows and the outbox, so side effects can never be lost and never fire without the money being recorded.

Example: a viewer pays KES 1,000 with a 5% fee and KES 15 provider cost.

| Account                            | Debit | Credit |
| ---------------------------------- | ----- | ------ |
| `clearing:provider` (cash arrived) | 1,000 |        |
| `expense:provider_fees`            | 15    |        |
| `clearing:provider` (fee netted)   |       | 15     |
| `revenue:taipan_fee`               |       | 50     |
| `liability:creator:{id}`           |       | 935    |

Every transaction nets to zero, and the database refuses it at `COMMIT` if it does not.

## Principles

1. The ledger is the source of truth: append-only, no `UPDATE`, no `DELETE`.
2. Balance is a projection, never written by business code.
3. Provider webhooks are untrusted, at-least-once and out of order, so every handler is idempotent.
4. Payments, Ledger, Entitlements and Payouts are separate concerns.
5. Reversal is a new compensating entry (storno).
6. Everything is recoverable, and a backup you have not restored is not a backup.

## Tech stack

Go, Gin, Postgres with GORM, Caddy, a self-hosted Telegram Bot API server (`--local` mode), Cloudflare R2 (MinIO in dev), ffmpeg, pgBackRest or WAL-G, and Testify.

## Project structure

```
taipan/
├── cmd/
│   ├── taipan/          # one binary: --role=api | worker
│   └── taipan-dev/      # [dev] seed, reset, pay, replay, advance, storno, check
├── internal/
│   ├── domain/          # pure rules: tenants, content, payments, ledger, ports
│   ├── service/         # use cases; only ledger_service.go posts money
│   ├── transport/       # HTTP webhooks and Telegram bot handlers
│   ├── infra/           # Postgres, payment providers, Telegram, R2, ffmpeg, AES-GCM
│   ├── worker/          # scheduler, outbox consumer, jobs
│   ├── devtools/        # [dev] fakes, simulators, inspector (build tag `devtools`)
│   └── platform/        # config, clock, money helpers
├── migrations/          # core, ledger (immutability + zero-sum guards), RLS
├── tests/               # run against real Postgres with a fake provider and clock
└── deploy/              # Caddyfile, Dockerfile, compose files, backup config
```

Layer rules: `domain` imports nothing internal, `service` depends on `domain`, and `transport` and `infra` implement or call them. Nothing imports `devtools`.

## Local development

You can test every flow (payments, callbacks, storno, expiry, payouts, backups) without real money, real providers or waiting for real time.

```bash
make dev-up        # Postgres, MinIO, mock Telegram, app and worker with devtools
make dev-seed      # tenants on each plan, viewers, posts, price plans, coupons
make dev-pay ref=<ref> outcome=success
make test
```

The dev CLI covers the rest:

```bash
taipan-dev advance 30d     # fast-forward the fake clock
taipan-dev storno <txn>    # reverse a transaction
taipan-dev payout          # run the payout flow
taipan-dev check           # run integrity checks
taipan-dev dump-ledger     # export the ledger
```

> [!NOTE]
> Dev code is compiled only with the `devtools` build tag and runs only when `APP_ENV=dev`. The production image is built without the tag, and the app refuses to start if devtools is enabled with `APP_ENV=prod`.

## Documentation

The full design lives in [`spec.md`](./spec.md): money model, ledger design, storno, payouts, entitlements, content storage, backup and disaster recovery, security checklist, test plan, pricing, and dev tools.
