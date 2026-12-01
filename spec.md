# Taipan: Payments, Ledger & Content Spec

Scope: money movement, ledger integrity, reversals, content storage. Extends the base design (Go + Gin + Postgres/GORM + Caddy, multi-tenant Telegram bots).

---

## 1. Principles

1. **Ledger is the source of truth.** Append-only, double-entry. Nothing is ever UPDATEd or DELETEd.
2. **Balance is a projection**, never written directly by business code.
3. **Provider webhooks are untrusted, at-least-once, and out of order.** Every handler is idempotent.
4. **Separation of concerns:** Payments (talk to providers) → Ledger (record money) → Entitlements (grant access) → Payouts (send money). Each communicates only through DB rows and the outbox.
5. **Reversal = storno** (a new compensating entry), which emits events that trigger side effects.
6. **Everything is recoverable.** Database, archive, secrets and config are backed up off-site, encrypted, and restore-tested regularly (see §9).

---

## 2. Money Model and Platform Cut

Taipan collects viewer payments into a platform-controlled account, takes its cut, and pays creators out. Revenue is two streams, both configurable per plan:

| Stream          | Rule (example, set in `plans`)                                           |
| --------------- | ------------------------------------------------------------------------ |
| Tenancy fee     | Flat monthly fee, paid by creator                                        |
| Transaction fee | `fee_bps` of each viewer payment (e.g. 500 = 5%) plus optional fixed fee |

Provider cost is **not** yours to absorb silently: record it as its own ledger line (`provider_fees`) and either pass it to the creator or fold it into your fee.

**Example: viewer pays KES 1,000, fee 5%, provider cost KES 15**

| Account                                  | Debit | Credit |
| ---------------------------------------- | ----- | ------ |
| `clearing:provider` (cash arrived)       | 1,000 |        |
| `expense:provider_fees`                  | 15    |        |
| `clearing:provider` (fee netted)         |       | 15     |
| `revenue:taipan_fee`                     |       | 50     |
| `liability:creator:{id}` (creator earns) |       | 935    |

Each transaction must net to zero. Creator payouts later debit `liability:creator` and credit `clearing:provider`.

**Compliance flag:** holding and forwarding third-party money can fall under payment-service-provider rules in Kenya. Prefer providers whose **wallets/sub-accounts hold the funds** (so you are orchestrating, not custodying), and get a lawyer to confirm. Also confirm each provider's acceptable-use policy covers your creator niches (especially adult content) _before_ integrating; this is the most common cause of frozen accounts.

---

## 3. Payment Providers (behind one interface)

```go
type PaymentProvider interface {
    Collect(ctx, CollectReq) (ProviderRef, error)   // STK push / invoice
    Payout(ctx, PayoutReq) (ProviderRef, error)
    VerifyWebhook(r *http.Request) (Event, error)   // signature check
    Status(ctx, ProviderRef) (Status, error)        // reconciliation
}
```

| Rail                                 | Recommended                                | Why                                                                                                                                                   |
| ------------------------------------ | ------------------------------------------ | ----------------------------------------------------------------------------------------------------------------------------------------------------- |
| M-Pesa collect + payout, bank payout | **PayHero Kenya** (primary)              | Kenyan aggregation layer for M-Pesa STK, Till, Paybill, banks and cards. Callback is treated as untrusted and confirmed through transaction status. |
| M-Pesa fallback / cards              | **Paystack Kenya**                         | M-Pesa (STK, Paybill, Till), PesaLink, cards, split payments and subaccounts.                                                                         |
| Crypto (USDT/USDC)                   | **NOWPayments** (primary), Cryptomus (alt) | IPN webhooks, stablecoin support. Settle into your own wallet, then payout via ledger.                                                                |

Keep Daraja direct as a later optimization once volume justifies a Paybill/Till of your own. Verify current fees, limits and policies on each provider before committing; they change.

Rules:

- Never trust the redirect or client. Credit only after verified webhook **and** a `Status()` confirmation for amounts above a threshold.
- Run a **nightly reconciliation job**: provider statement vs ledger `clearing:*` accounts. Mismatches open a `recon_issues` row, never an auto-fix.

---

## 4. Ledger Design

### Tables (Postgres)

```sql
accounts(id, tenant_id, type, owner_ref, currency, created_at)
  -- types: clearing, liability_creator, revenue_taipan, expense_provider,
  --        liability_viewer_refund, ...

ledger_transactions(id, tenant_id, kind, idempotency_key UNIQUE,
                    reverses_txn_id NULL REFERENCES ledger_transactions,
                    reason, created_at)

ledger_entries(id, txn_id, account_id, direction CHECK in ('D','C'),
               amount_minor BIGINT CHECK > 0, currency, created_at)

account_balances(account_id PK, balance_minor, last_entry_id, updated_at)
  -- projection only

payments(id, tenant_id, viewer_id, provider, provider_ref UNIQUE,
         status, amount_minor, currency, ledger_txn_id NULL)
payouts(id, tenant_id, provider, provider_ref UNIQUE, status,
        amount_minor, destination_id, ledger_txn_id NULL)
outbox(id, topic, payload JSONB, created_at, processed_at NULL)
```

All money in **integer minor units**. Never floats.

### Integrity enforcement (in the DB, not just Go)

- `REVOKE UPDATE, DELETE, TRUNCATE` on `ledger_*` for the app role, plus a `BEFORE UPDATE OR DELETE` trigger that raises.
- **Deferred constraint trigger:** per `txn_id`, `SUM(debits) = SUM(credits)` per currency, checked at COMMIT.
- `idempotency_key UNIQUE` (e.g. `mpesa:{CheckoutRequestID}`) makes duplicate callbacks a no-op.
- `account_balances` updated **inside the same transaction** as the entries, with `SELECT ... FOR UPDATE` on affected balance rows, locked in ascending `account_id` order to avoid deadlocks.
- A payout must pass `balance >= amount` while holding the row lock. Payouts go through a **hold** first (see §6).

### Posting flow (ACID, single DB transaction)

```
BEGIN
  insert idempotency row / ledger_transactions (conflict → return existing)
  lock balance rows (ordered)
  insert ledger_entries
  update account_balances
  update payments.status, set ledger_txn_id
  insert outbox(topic='payment.settled')
COMMIT
```

The outbox row commits atomically with the money, so side effects can never be lost or fire without the money being recorded.

---

## 5. Storno (Reversal)

Used for refunds, chargebacks, M-Pesa reversals, fraud, mistaken credits.

1. Create a new `ledger_transactions` row with `reverses_txn_id = original`, `kind = 'storno'`, and a mandatory `reason`.
2. Post **mirror entries** (every original debit becomes a credit and vice versa). The original is untouched.
3. Constraint: one original can be reversed **at most once** (`UNIQUE(reverses_txn_id)`); partial refunds are separate `kind='refund'` transactions that reference the original.
4. If the creator has already been paid out and `liability:creator` would go negative, the balance goes negative: create a **receivable/debt** state, block further payouts, and net it against future earnings.
5. Emit `ledger.storno` to the outbox.

### Storno side effects (outbox consumers, idempotent)

| Event                               | Actions                                                                                                                                                                                 |
| ----------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `ledger.storno` on a viewer payment | Revoke entitlement (`expires_at = now()`), invalidate any signed content/session tokens, remove from gated channel/group if used, message viewer and creator, flag viewer if chargeback |
| `ledger.storno` on a creator payout | Mark payout failed, restore creator balance, notify creator, re-queue or hold payouts                                                                                                   |
| `ledger.storno` on a tenancy fee    | Suspend tenant: deregister webhook or return a "suspended" reply, pause worker jobs                                                                                                     |

Note: Telegram has no real "login." "Logging out" means revoking the entitlement row, rotating any signed URLs/tokens for web delivery, and removing channel access. The bot checks entitlements on every request, so access dies instantly.

Consumers poll the outbox with `FOR UPDATE SKIP LOCKED`, mark `processed_at` on success, and retry with backoff.

---

## 6. Payouts

1. Creator requests a payout, or a schedule triggers it (min threshold, e.g. KES 500).
2. **Hold txn:** debit `liability:creator`, credit `liability:payout_pending`. Balance is reserved.
3. Call `provider.Payout()` with `idempotency_key = payout.id`.
4. Webhook success → debit `payout_pending`, credit `clearing:provider`.
5. Webhook failure → **storno the hold** (funds return to the creator).
6. Rails per creator destination: M-Pesa phone/Till/Paybill, bank (account + bank_code), crypto wallet (stablecoin, with chain/address validation and test-send for large first payouts). Validate the destination before first use.

Payout state machine: `requested → held → submitted → paid | failed`. Transitions are append-only rows in `payout_events`.

---

## 7. Entitlements (separate from money)

```sql
entitlements(id, tenant_id, viewer_id, scope, starts_at, expires_at,
             source_payment_id, revoked_at NULL, revoke_reason)
```

- Created by the `payment.settled` consumer, never by the payment handler directly.
- Access check = latest non-revoked row with `expires_at > now()`.
- Expiry worker: `SELECT ... WHERE expires_at BETWEEN now() AND now()+24h AND reminded=false` → send renew button; after expiry, nothing to "lock" because access is evaluated at read time (the worker only sends notifications).
- Renewals extend from `max(now, expires_at)`.

---

## 8. Content Storage (videos and images)

**Goal:** minimum storage and bandwidth cost, no vendor lock-in, no VPS disk bloat.

### Tiered approach

| Tier     | What                                           | Where                                                                                          |
| -------- | ---------------------------------------------- | ---------------------------------------------------------------------------------------------- |
| Delivery | Telegram `file_id`                             | Telegram servers (free storage and egress)                                                     |
| Archive  | Original + processed copy                      | Object storage, S3-compatible (Cloudflare R2 recommended: no egress fees; Backblaze B2 as alt) |
| Metadata | hash, size, mime, duration, `file_id`s, status | Postgres                                                                                       |

### Upload pipeline

1. Creator sends media to their bot. The bot receives a `file_id`; store it immediately (`content_assets.tg_file_id`).
2. A worker fetches the file (via the **local Bot API server**; the cloud API only allows downloads up to 20 MB), computes **SHA-256** (dedupe per tenant), and stores the original in object storage under `tenant/{id}/{sha256}`.
3. Generate (ffmpeg, async, low-priority queue): a **blurred/short preview** (free teaser), a thumbnail, and for large videos an H.264 transcode.
4. Send with **`protect_content=true`** to block forwarding and saving. Optional per-viewer visible watermark for high-value content (deters leaks; stored copies remain unwatermarked).
5. Postgres never stores blobs.

### Limits, gotchas and patches

| #   | Problem                                                                                                                                                                 | Patch                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                      |
| --- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 1   | **`file_id` is bot-specific.** It works only with the bot that received it, so moving a creator to a new bot breaks every post.                                         | Keep the archive copy in R2 as the master. Add `content_assets.tg_file_ids JSONB` keyed by `bot_id`. A "rebind" job re-uploads from R2 to the new bot and rewrites the key. Never treat `file_id` as the only reference.                                                                                                                                                                                                                                                                                                   |
| 2   | **Standard cloud Bot API: bots can upload only 50 MB and download only 20 MB** (`getFile`). The archive worker cannot fetch a 200 MB video a creator sent to their bot. | Run a **self-hosted Telegram Bot API server in `--local` mode** (Docker, same VPS or a small second one behind Caddy). It allows uploads up to 2000 MB and downloads with no size limit, and `getFile` returns a local path so no HTTP copy is needed. Needs your own `api_id`/`api_hash` from my.telegram.org. Register each tenant bot against it (call `logOut` on the cloud API first; moving a bot back to the cloud API is blocked for about 10 minutes afterwards, so treat the switch as one-way in your runbook). |
| 3   | **Local server becomes a single point of failure and holds bot state on disk.**                                                                                         | Persist its working directory on a volume, back it up, run it as a systemd/Docker service with restart-always, and monitor it. Keep the webhook path in Caddy unchanged so tenants are unaffected. Bots can be moved between local servers by copying the bot's subdirectory (documented in the tdlib README).                                                                                                                                                                                                             |
| 4   | **Uploads over 2000 MB.**                                                                                                                                               | Reject early with a clear message, or transcode (H.264, capped bitrate). For long videos, split into parts as separate posts (`part_no` on `content_assets`).                                                                                                                                                                                                                                                                                                                                                              |
| 5   | **Large transcodes block the app.**                                                                                                                                     | Run ffmpeg in a separate worker container with a CPU limit and a job queue (Postgres `SKIP LOCKED` is enough). Cap concurrent jobs. Deliver the original `file_id` first; swap in the transcoded one when ready.                                                                                                                                                                                                                                                                                                           |
| 6   | **Telegram can delete or restrict media** (policy takedowns, account bans).                                                                                             | The R2 archive is your recovery path. Verify the archive after upload (size + SHA-256 match) before marking an asset `ready`.                                                                                                                                                                                                                                                                                                                                                                                              |
| 7   | **`protect_content` is not DRM.** Screen recording and phone cameras still work.                                                                                        | Treat it as a deterrent. Add per-viewer visible watermarks for premium content, log delivery (`deliveries` table: viewer, asset, time) for leak tracing, and state this limit in creator terms.                                                                                                                                                                                                                                                                                                                            |
| 8   | **Re-sending by `file_id` can fail** (file expired or invalid on rare occasions).                                                                                       | On a send error, fall back to re-uploading from R2, then store the new `file_id`. Log it.                                                                                                                                                                                                                                                                                                                                                                                                                                  |
| 9   | **Duplicate uploads waste space.**                                                                                                                                      | `UNIQUE(tenant_id, sha256)`. If the hash exists, reuse the existing asset and `file_id` and skip the archive step.                                                                                                                                                                                                                                                                                                                                                                                                         |
| 10  | **Archive cost grows with abandoned tenants.**                                                                                                                          | Purge archives of lapsed tenants after a 30-day grace period, log the deletion, and store only hashes afterwards.                                                                                                                                                                                                                                                                                                                                                                                                          |
| 11  | **Illegal or abusive content.**                                                                                                                                         | Hash-match uploads against known lists where available, provide a takedown endpoint, and give yourself the right to suspend a tenant. Required for any adult-adjacent creators.                                                                                                                                                                                                                                                                                                                                            |

Delivery to viewers never touches your VPS: the bot re-sends by `file_id`, so Telegram carries the bandwidth. If you later add web delivery, use short-lived signed R2 URLs (about 5 minutes) tied to an active entitlement.

### Tables

```sql
content_assets(id, tenant_id, sha256, size_bytes, mime, duration_s,
               tg_file_id, tg_preview_file_id, archive_key,
               status, created_at)           -- UNIQUE(tenant_id, sha256)
posts(id, tenant_id, asset_id, price_minor, access_type, position, pinned, created_at)
```

`position` is managed by your ordering library (DRowOrdering); reordering touches only `posts.position`, never media.

---

## 9. Backup and Disaster Recovery

**Targets (adjust to your risk appetite):** RPO <= 5 minutes (max data loss), RTO <= 1 hour (time to restore service).

### What is backed up

| Asset                                                                        | Method                                                                                                                     | Frequency                                                | Destination                                                                                                         |
| ---------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------- |
| **PostgreSQL** (ledger, tenants, entitlements, outbox)                       | Base backup + **continuous WAL archiving** (pgBackRest or WAL-G) enabling point-in-time recovery                           | Weekly full, daily incremental, WAL shipped continuously | S3-compatible bucket at a **different provider or region** than the VPS (e.g. Backblaze B2 if the archive is on R2) |
| **Ledger checkpoint**                                                        | Daily record of `last_entry_id`, entry count, per-currency sum and a rolling hash over all entries                         | Daily                                                    | Stored off-system (backup bucket plus a separate copy, e.g. a private repo or email to ops)                         |
| **Content archive** (R2 originals)                                           | Bucket **versioning + object lock** (protects against deletion and ransomware) and replication to a second bucket/provider | Continuous                                               | Second provider                                                                                                     |
| **Encryption keys and secrets** (AES key, provider API keys, DB credentials) | Sealed offline copy plus password manager or KMS. **Never in the same bucket as the data they protect.**                   | On change                                                | Two separate locations                                                                                              |
| **Telegram local Bot API server data dir**                                   | Volume snapshot (bot state). Not critical: `file_id`s can be rebuilt from the R2 archive via the rebind job                | Daily                                                    | Backup bucket                                                                                                       |
| **Config and infra** (`Caddyfile`, compose, Dockerfile, migrations)          | Git is the backup. Caddy certificates are re-issued automatically                                                          | Every commit                                             | GitHub                                                                                                              |
| **VPS**                                                                      | Provider snapshot for fast rebuild                                                                                         | Weekly                                                   | Provider                                                                                                            |

All database and file backups are **client-side encrypted** before upload. Retention: 35 days of PITR, monthly full backups kept for 12 months. **Financial records likely have a legal retention period** (confirm with an accountant; often several years), so keep ledger exports for that period.

### Ledger-specific safeguards

- Because the ledger is append-only, a daily **incremental export** (entries with `id > last_exported_id`) is cheap, easy to verify, and gives a second recovery path independent of Postgres backups.
- Each export file includes its hash and the previous export's hash (a hash chain). Any tampering or gap is detectable.
- `account_balances` is never restored on its own. After any restore, **rebuild it from the entries** and compare to the restored projection; a mismatch means the restore point is inconsistent.

### After a restore (gap handling)

Restoring to a point before the failure means the last few minutes of ledger writes may be lost while the providers already moved money. Run this sequence:

1. Keep webhooks returning 503 until the restore is verified. Providers and Telegram retry (Telegram holds pending updates for a limited time), and idempotency keys make replays safe.
2. Run the integrity checks: every transaction nets to zero, balances equal the sum of entries, checkpoint hash matches.
3. Run reconciliation against provider statements for the lost window. Missing payments are re-posted through the normal posting path; missing payouts are checked at the provider before any retry (never re-send blindly).
4. Reopen webhooks, then re-run entitlement derivation for the affected window.

### Verification (a backup you have not restored is not a backup)

- **Monthly automated restore drill:** restore the latest backup into a scratch database, run the integrity checks and a reconciliation dry-run, and record the result.
- **Alerts:** no successful base backup in 26 hours, WAL archiving lag over 5 minutes, backup size drops sharply, drill failure, archive replication lag.
- **Quarterly manual drill:** rebuild the whole stack on a fresh VPS from Git + backups + sealed secrets, and time it against the RTO.

### Failure scenarios

| Scenario                              | Recovery                                                                                                                                               |
| ------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------ |
| Accidental bad data change            | PITR to just before the change into a side database; copy back the specific rows or post storno/adjustment entries (the ledger itself is never edited) |
| Database corruption or VPS loss       | Rebuild VPS, restore latest base backup and WAL, run post-restore sequence                                                                             |
| Provider account freeze               | Switch the provider registry to the fallback rail; payouts held until resolved; ledger already shows what is owed                                      |
| Archive bucket loss or compromise     | Restore from the second-provider replica or object-lock versions                                                                                       |
| Telegram removes or invalidates media | Rebind from the R2 archive                                                                                                                             |
| Lost encryption key                   | Unrecoverable for encrypted fields by design, so the sealed offline copy is mandatory                                                                  |
| Ransomware or malicious admin         | Object-lock backups and separate credentials for the backup bucket (write-only from the app)                                                           |

Later, when volume justifies it, add a **streaming standby replica** for faster failover; backups remain necessary either way.

---

## 10. Security Checklist

- AES-256-GCM for BotFather tokens and payout destinations, with the key in env/KMS, never in the DB. Rotate via key-id column.
- Webhook endpoints: signature verification, replay window, IP allowlist where the provider publishes IPs, Caddy rate limits.
- Tenant isolation: every query scoped by `tenant_id`; add Postgres RLS as defense-in-depth.
- Audit log of admin actions (storno, manual adjustments). Manual adjustments are ledger transactions with `kind='adjustment'`, two-person approval.
- Payout fraud controls: new-destination cooling period, velocity limits, alert on first large payout.

---

## 11. Test Plan (Testify)

| Test                                      | Asserts                                                                   |
| ----------------------------------------- | ------------------------------------------------------------------------- |
| Duplicate callback ×N concurrent          | Exactly one ledger txn, one entitlement                                   |
| Unbalanced txn                            | Rejected by DB constraint                                                 |
| UPDATE/DELETE on ledger                   | Fails                                                                     |
| Storno of a viewer payment                | Mirror entries, balances correct, entitlement revoked, tokens invalidated |
| Double storno                             | Rejected by `UNIQUE(reverses_txn_id)`                                     |
| Payout vs concurrent sales                | No overdraft; correct final balance                                       |
| Payout failure webhook                    | Hold stormed, funds restored                                              |
| Crash between steps                       | Outbox guarantees side effects after restart                              |
| Tenant A reads tenant B                   | Always denied                                                             |
| Reconciliation with injected mismatch     | `recon_issues` row created                                                |
| Restore drill from backup                 | Integrity checks pass, balances rebuild equals projection                 |
| Tampered ledger export                    | Hash chain verification fails                                             |
| Replay of provider webhooks after restore | No duplicate postings                                                     |

---

## 12. Build Order

1. Schema + DB triggers + ledger posting service (with tests).
   _Build the fake clock, fake provider and seeder (§14) alongside this step so every later step is testable locally._
2. PayHero collect + webhook → status confirmation → ledger → entitlement (M-Pesa end to end).
3. Outbox consumer + storno flow.
4. Payout state machine (M-Pesa, then bank).
5. Content pipeline (file_id + R2 archive + preview).
6. NOWPayments crypto rail.
7. Plans and pricing (§13): Taipan plans, `/pricing` menu, coupons, price snapshots, plan renewals.
8. Reconciliation job, reminders, referral credits (as ledger entries).
9. **Backups (set up before taking real money):** WAL archiving, encrypted off-site copies, ledger checkpoint job, first restore drill. Archive replication once the content pipeline is live.

---

## 13. Pricing and Plan Configuration

### A. Taipan plans (what creators pay you)

Flat monthly fee plus a transaction cut that falls as the plan rises. **Numbers below are starting suggestions, not market data; tune before launch.** Stored in `plans`, never hard-coded.

| Plan     | Monthly fee  | Cut (`fee_bps`) | Limits                                     |
| -------- | ------------ | --------------- | ------------------------------------------ |
| Trial    | Free, 7 days | 0               | 3 posts, "Monetized via @TaipanBot" footer |
| Starter  | ~KES 1,500   | ~800            | Capped posts and storage, footer stays     |
| Pro      | ~KES 4,000   | ~400            | No footer, tiers, coupons, faster payouts  |
| Business | ~KES 10,000  | ~200            | Highest limits, priority support           |

- Creator picks a plan in @TaipanBot and pays by M-Pesa or crypto. The charge is a ledger transaction (`revenue:taipan_subscription`), like any other payment.
- Upgrades and downgrades apply at the next billing cycle. An unpaid plan enters a grace period, then the tenant is suspended (storno-style side effects: webhook returns "suspended", workers paused).
- `/save` uses these plans to show the creator's yearly cost against OnlyFans, Patreon and Gumroad.

### B. Creator pricing (what viewers pay), configured in the creator's bot

Entry point: `/pricing` (inline-button menu) and per-post options in `/post`.

| Setting            | Options                                                             |
| ------------------ | ------------------------------------------------------------------- |
| Subscription plans | Name, price, duration (7/30/90/365 days or custom), what it unlocks |
| Pay-per-drop       | Price per post; access lifetime or N days                           |
| Tiers              | e.g. Basic / VIP / Signals, each with price and content scope       |
| Free preview       | Blurred or short teaser; number of free posts                       |
| Discounts          | Coupon codes, first-period price, bundles                           |
| Currency           | KES or USD display; crypto priced in USDT/USDC                      |
| Reminders          | 24h renewal reminder on/off                                         |

Post access types: `public`, `subscribers`, `tier:<id>`, `pay_per_drop`. Editable later via "edit access".

### C. Guardrails

- A price change affects **new purchases only**; existing viewers keep what they paid for.
- Enforce a minimum price above the provider's minimum, and show the creator their **net after provider fee and Taipan cut** before they confirm.
- Rate-limit price edits and write every change to `price_audit`.
- Each payment stores a **snapshot** (price, currency, fee_bps, plan id) so ledger postings stay correct after later changes.
- Coupons: unique code per tenant, usage cap, expiry, and redemption recorded atomically with the payment (no double redemption under concurrency).

### D. Data

```sql
plans(id, name, monthly_fee_minor, fee_bps, limits JSONB, active)
tenant_plans(tenant_id, plan_id, status, current_period_end, grace_until)
price_plans(id, tenant_id, name, kind, price_minor, currency,
            duration_days, scope, active)          -- kind: subscription|tier|drop
coupons(id, tenant_id, code, kind, value, max_uses, used_count, expires_at)
price_audit(id, tenant_id, actor, entity, before JSONB, after JSONB, created_at)
payments += price_snapshot JSONB, coupon_id NULL
posts    += access_type, price_minor NULL, tier_id NULL
```

Code placement: plan and price rules in `domain/tenant.go` and `domain/content.go`; plan subscription in `tenant_service.go`; price plans, coupons and access types in `content_service.go`; the `/pricing` menu in `transport/bot/creator.go`; tables in `migrations/001_core.sql`.

---

## 14. Dev Tools (local testing)

**Goal:** test every flow (payments, callbacks, storno, expiry, payouts, backups) locally without real money, real providers or waiting for real time.

**Safety:** all dev code sits behind the Go build tag `devtools` and runs only when `APP_ENV=dev`. The production image is built without the tag, endpoints bind to `127.0.0.1`, and the app **refuses to start** if devtools is enabled with `APP_ENV=prod`.

| Tool                                          | What it does                                                                                                                                                                                       |
| --------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **Fake payment provider**                     | Implements `PaymentProvider`. Simulates M-Pesa STK, bank and crypto with selectable outcomes: success, failure, timeout, delayed, **duplicate callback**, **out-of-order callbacks**, wrong amount |
| **Webhook simulator**                         | Sends signed provider callbacks to the real handlers (e.g. `make dev-pay ref=... outcome=success`) and can replay any stored webhook                                                               |
| **Fake Telegram**                             | Mock Bot API server that records everything the bot sends (text, media, removals) and a **fake-user** command that posts updates as any viewer or creator, so flows run with no real Telegram      |
| **Fake clock**                                | Injectable `Clock` used by domain and workers. Fast-forward time to test expiry, reminders and payout schedules instantly                                                                          |
| **Seeder**                                    | Creates tenants on each plan, viewers, posts, price plans and coupons with known IDs                                                                                                               |
| **Ledger inspector** (`/dev`, localhost only) | Trial balance, per-transaction view, balances vs entries check, entitlement list, outbox queue, sent messages, webhook log                                                                         |
| **Fault injection**                           | Toggles to crash mid-transaction, delay a commit, or drop an outbox consumer, to prove idempotency and recovery                                                                                    |
| **Scenario runner**                           | Scripted end-to-end scenarios: pay → access → storno → access revoked; payout fail → hold restored; restore drill                                                                                  |
| **Local object storage**                      | MinIO in compose, standing in for R2                                                                                                                                                               |
| **Real-bot mode**                             | A tunnel (cloudflared or ngrok) plus sandbox keys (PayHero, NOWPayments, Daraja) for occasional tests with a real test bot                                                                        |

Dev CLI (`taipan-dev`): `seed`, `reset`, `pay`, `replay`, `advance 30d`, `storno <txn>`, `payout`, `check` (run integrity checks), `dump-ledger`.

Compose profile `dev`: Postgres, MinIO, mock Telegram, app and worker with devtools.

---

## 15. Project Structure

One Go module, layered. Domain imports nothing internal; services depend on domain; transport and infra implement or call them. `[dev]` marks files compiled only with the `devtools` tag.

```
taipan/
├── cmd/
│   ├── taipan/main.go              # One binary: --role=api | worker. DI wiring, shutdown
│   └── taipan-dev/main.go          # [dev] Dev CLI: seed, reset, pay, replay, advance, storno, check
│
├── internal/
│   ├── domain/                     # LAYER 1: pure rules
│   │   ├── tenant.go               # Tenant, Plan, fee_bps, plan status, plan rules
│   │   ├── content.go              # Posts, assets, price plans, coupons, access types, viewers, entitlements, ordering
│   │   ├── payments.go             # Payment/Payout state machines, outbox event types
│   │   ├── ledger.go               # Accounts, transactions, entries, invariants, storno rules
│   │   └── ports.go                # Interfaces (repos, provider, messenger, store, clock) + typed errors
│   │
│   ├── service/                    # LAYER 2: use cases
│   │   ├── tenant_service.go       # Onboarding, plan subscribe/upgrade, token validation, webhook provisioning, suspension, /save /demo /refer
│   │   ├── content_service.go      # /post, price plans, coupons, access types, pin/reorder, archive, dedupe, previews, rebind
│   │   ├── access_service.go       # Paywall check, grant/revoke entitlements, renewals
│   │   ├── billing_service.go      # Checkout (price snapshot, coupon), settled/failed payments, payouts
│   │   └── ledger_service.go       # Only writer of money: posting, fee split, storno, idempotency, recon, checkpoints
│   │
│   ├── transport/                  # LAYER 3a: inbound, thin
│   │   ├── http/
│   │   │   ├── router.go           # Routes, middleware (tenant resolve, rate limit, recovery), health
│   │   │   └── webhooks.go         # /webhook/master, /webhook/tenant/:id, payment callbacks
│   │   └── bot/
│   │       ├── dispatcher.go       # Update routing
│   │       ├── master.go           # @TaipanBot: onboarding, plans, billing, growth commands
│   │       ├── creator.go          # Creator admin: /post, /pricing, pin, payouts, stats
│   │       ├── viewer.go           # View Content, pay, renew
│   │       └── messages.go         # All user-facing text and keyboards
│   │
│   ├── infra/                      # LAYER 3b: outbound, implements ports
│   │   ├── postgres/
│   │   │   ├── db.go               # Connection, WithTx, lock helpers, GORM models and mappers
│   │   │   ├── core_repo.go        # Tenants, plans, price plans, coupons, content, viewers, entitlements
│   │   │   ├── payment_repo.go     # Payments, payouts, events
│   │   │   ├── ledger_repo.go      # Append-only entries, balances, checkpoints, ordered row locks
│   │   │   └── outbox_repo.go      # Enqueue, claim (SKIP LOCKED), mark processed
│   │   ├── payments/
│   │   │   ├── payhero.go          # M-Pesa STK, status confirmation, callback parsing
│   │   │   ├── nowpayments.go      # Crypto collect/payout, IPN verify
│   │   │   ├── paystack.go         # Fallback rail (add when needed)
│   │   │   └── registry.go         # Pick provider by rail/currency (dev build adds the fake)
│   │   ├── telegram.go             # Bot API client (local server) + messenger
│   │   ├── media/
│   │   │   ├── r2.go               # Object storage (S3-compatible; MinIO in dev)
│   │   │   └── ffmpeg.go           # Transcode, thumbnail, blurred preview
│   │   └── aesgcm.go               # Encrypt/decrypt tokens and payout destinations
│   │
│   ├── worker/                     # Jobs call services only
│   │   ├── scheduler.go            # Registers and runs jobs (uses Clock)
│   │   ├── outbox_consumer.go      # Event fan-out (storno side effects)
│   │   └── jobs.go                 # Reminders, plan renewals/grace, payout runner, media queue, recon, checkpoint, backup verify
│   │
│   ├── devtools/                   # [dev] build tag `devtools`, never in prod image
│   │   ├── fakeprovider.go         # Fake M-Pesa/bank/crypto with outcome switches
│   │   ├── faketelegram.go         # Mock Bot API + fake-user update sender + message recorder
│   │   ├── webhooksim.go           # Signed callback sender, replay, duplicate/out-of-order
│   │   ├── seed.go                 # Seed tenants, plans, viewers, posts, prices, coupons
│   │   ├── faults.go               # Fault injection toggles
│   │   ├── scenarios.go            # Scripted end-to-end scenarios
│   │   └── inspector.go            # /dev pages: ledger, balances, entitlements, outbox, messages
│   │
│   └── platform/
│       ├── config.go               # Env loading and validation (refuses devtools in prod)
│       ├── clock.go                # Clock interface: real clock; fake clock in dev
│       └── money.go                # Minor-unit helpers, rounding, currency
│
├── migrations/
│   ├── 001_core.sql                # Tenants, plans, tenant_plans, price_plans, coupons, price_audit, viewers, posts, assets, entitlements, payments, payouts, outbox
│   ├── 002_ledger.sql              # Accounts, transactions, entries, balances, checkpoints, immutability and zero-sum guards
│   └── 003_rls.sql                 # Row-level security by tenant
│
├── tests/                          # Testify, against real Postgres, using the fake provider and fake clock
│   ├── testutil/testutil.go        # DB container, fixtures
│   ├── ledger_test.go              # Invariants, immutability, idempotency, double storno, payout races
│   ├── flows_test.go               # Payment→entitlement, storno side effects, expiry, payout failure, pricing and coupons
│   └── integrity_test.go           # Tenant isolation, restore drill checks, export hash chain, webhook replay
│
├── deploy/
│   ├── Caddyfile
│   ├── Dockerfile                  # Prod image (no devtools tag), includes ffmpeg
│   ├── docker-compose.yml          # app, worker, postgres, caddy, telegram-bot-api (local mode)
│   ├── docker-compose.dev.yml      # Dev profile: postgres, MinIO, mock Telegram, app+worker with devtools
│   └── backup/
│       ├── pgbackrest.conf         # WAL archiving, base backups, encryption, off-site repo
│       └── drill.sh                # Scheduled restore into scratch DB + integrity run
│
├── .github/workflows/ci-cd.yml     # Lint, test, build (with and without devtools tag), deploy
├── .env.example
├── spec.md
├── Makefile                        # run, test, migrate, lint, dev-up, dev-seed, dev-pay, dev-reset
└── go.mod
```

Layer rules: `devtools` may import any layer but nothing imports `devtools`, except the registry and `main.go` through build-tagged files. Only `ledger_service.go` posts money.
