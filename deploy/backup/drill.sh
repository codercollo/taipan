#!/usr/bin/env bash
set -Eeuo pipefail

# Restore into an isolated PostgreSQL data directory. This script must run on
# a host with pgBackRest, PostgreSQL client/server tools, and the same sealed
# repository credentials used by production.
: "${PGBACKREST_STANZA:=taipan}"
: "${RESTORE_PGDATA:=/var/lib/postgresql/restore-drill}"
: "${RESTORE_PORT:=55432}"
: "${RESTORE_DB:=taipan_restore}"
: "${PGBACKREST_REPO_TYPE:=s3}"
: "${PGBACKREST_CONFIG:=/etc/pgbackrest/pgbackrest.conf}"

case "$RESTORE_PGDATA" in
  ""|/|/var|/var/lib|/var/lib/postgresql) echo "RESTORE_PGDATA must be an isolated data directory" >&2; exit 2 ;;
esac

require_var() {
  local name="$1"
  if [[ -z "${!name:-}" ]]; then
    echo "missing required environment variable: $name" >&2
    exit 2
  fi
}

render_pgbackrest_config() {
  local repo_type="$1"
  local out="$2"
  require_var "PGBACKREST_CIPHER_PASS"
  case "$repo_type" in
    s3)
      require_var "PGBACKREST_S3_ENDPOINT"
      require_var "PGBACKREST_S3_BUCKET"
      require_var "PGBACKREST_S3_KEY"
      require_var "PGBACKREST_S3_KEY_SECRET"
      cat >"$out" <<EOF
[global]
repo1-type=s3
repo1-path=/pgbackrest
repo1-s3-endpoint=${PGBACKREST_S3_ENDPOINT}
repo1-s3-bucket=${PGBACKREST_S3_BUCKET}
repo1-s3-region=${PGBACKREST_S3_REGION:-us-east-1}
repo1-s3-key=${PGBACKREST_S3_KEY}
repo1-s3-key-secret=${PGBACKREST_S3_KEY_SECRET}
EOF
      ;;
    gcs|gcp)
      require_var "PGBACKREST_GCS_BUCKET"
      require_var "PGBACKREST_GCS_KEY"
      cat >"$out" <<EOF
[global]
repo1-type=gcs
repo1-path=/pgbackrest
repo1-gcs-bucket=${PGBACKREST_GCS_BUCKET}
repo1-gcs-key=${PGBACKREST_GCS_KEY}
repo1-gcs-key-type=${PGBACKREST_GCS_KEY_TYPE:-service}
EOF
      if [[ -n "${PGBACKREST_GCS_ENDPOINT:-}" ]]; then
        printf 'repo1-gcs-endpoint=%s\n' "${PGBACKREST_GCS_ENDPOINT}" >>"$out"
      fi
      ;;
    azure)
      require_var "PGBACKREST_AZURE_ACCOUNT"
      require_var "PGBACKREST_AZURE_CONTAINER"
      require_var "PGBACKREST_AZURE_KEY"
      cat >"$out" <<EOF
[global]
repo1-type=azure
repo1-path=/pgbackrest
repo1-azure-account=${PGBACKREST_AZURE_ACCOUNT}
repo1-azure-container=${PGBACKREST_AZURE_CONTAINER}
repo1-azure-key=${PGBACKREST_AZURE_KEY}
repo1-azure-key-type=${PGBACKREST_AZURE_KEY_TYPE:-shared}
EOF
      if [[ -n "${PGBACKREST_AZURE_ENDPOINT:-}" ]]; then
        printf 'repo1-azure-endpoint=%s\n' "${PGBACKREST_AZURE_ENDPOINT}" >>"$out"
      fi
      ;;
    *)
      echo "unsupported PGBACKREST_REPO_TYPE: $repo_type (expected s3, gcs, or azure)" >&2
      exit 2
      ;;
  esac
  cat >>"$out" <<EOF
repo1-cipher-type=aes-256-cbc
repo1-cipher-pass=${PGBACKREST_CIPHER_PASS}
repo1-retention-full=4
repo1-retention-diff=14
repo1-retention-archive=35
repo1-bundle=y
repo1-block=y
compress-type=zst
compress-level=3
start-fast=y
archive-async=y
spool-path=/var/spool/pgbackrest
log-level-console=info
log-level-file=detail
repo1-storage-verify-tls=y

[${PGBACKREST_STANZA}]
pg1-path=${RESTORE_PGDATA}
pg1-port=${RESTORE_PORT}
pg1-user=${PGUSER:-postgres}
EOF
}

RUNTIME_CONFIG=""
cleanup() {
  pg_ctl -D "$RESTORE_PGDATA" -m fast -w stop || true
  if [[ -n "$RUNTIME_CONFIG" ]]; then
    rm -f -- "$RUNTIME_CONFIG"
  fi
}
trap cleanup EXIT

ACTIVE_CONFIG="$PGBACKREST_CONFIG"
if [[ ! -f "$ACTIVE_CONFIG" ]] || grep -q '\${' "$ACTIVE_CONFIG"; then
  RUNTIME_CONFIG="$(mktemp)"
  chmod 600 "$RUNTIME_CONFIG"
  render_pgbackrest_config "$PGBACKREST_REPO_TYPE" "$RUNTIME_CONFIG"
  ACTIVE_CONFIG="$RUNTIME_CONFIG"
fi

rm -rf -- "$RESTORE_PGDATA"
install -d -m 700 "$RESTORE_PGDATA"
pgbackrest --config="$ACTIVE_CONFIG" --stanza="$PGBACKREST_STANZA" --pg1-path="$RESTORE_PGDATA" restore --delta --type=latest
pg_ctl -D "$RESTORE_PGDATA" -o "-p $RESTORE_PORT" -w start

createdb -p "$RESTORE_PORT" "$RESTORE_DB" 2>/dev/null || true
export PGPORT="$RESTORE_PORT"
export PGDATABASE="$RESTORE_DB"

psql -v ON_ERROR_STOP=1 -c "SELECT 1 FROM ledger_transactions LIMIT 1" >/dev/null
psql -v ON_ERROR_STOP=1 <<'SQL'
DO $$ BEGIN
  IF EXISTS (SELECT 1 FROM ledger_entries GROUP BY txn_id,currency
    HAVING COALESCE(SUM(amount_minor) FILTER (WHERE direction='D'),0) <> COALESCE(SUM(amount_minor) FILTER (WHERE direction='C'),0)) THEN
    RAISE EXCEPTION 'ledger transaction is not zero-sum';
  END IF;
  IF EXISTS (SELECT 1 FROM account_balances b LEFT JOIN
    (SELECT account_id, COALESCE(SUM(CASE WHEN direction='D' THEN amount_minor ELSE -amount_minor END),0) balance
     FROM ledger_entries GROUP BY account_id) e ON e.account_id=b.account_id
    WHERE b.balance_minor <> COALESCE(e.balance,0)) THEN
    RAISE EXCEPTION 'account balance projection mismatch';
  END IF;
  IF EXISTS (SELECT 1 FROM ledger_checkpoints WHERE last_entry_id > (SELECT COALESCE(MAX(id),0) FROM ledger_entries)) THEN
    RAISE EXCEPTION 'ledger checkpoint points past ledger';
  END IF;
END $$;
SQL

if [[ -n "${TAIPAN_DEV_BIN:-}" ]]; then
  DATABASE_URL="postgres:///${RESTORE_DB}?host=${PGHOST:-localhost}&port=${RESTORE_PORT}" "$TAIPAN_DEV_BIN" check
fi
echo "restore drill passed"
