#!/usr/bin/env bash
# Keeper job: extends the TTL of every indexed persistent entry in the
# remittance hub by calling its admin-only bump_all entrypoint.
set -euo pipefail
: "${KEEPER_SECRET_KEY:?KEEPER_SECRET_KEY must be set}"
: "${REMITTANCE_HUB_CONTRACT_ID:?REMITTANCE_HUB_CONTRACT_ID must be set}"
: "${ADMIN_ADDRESS:?ADMIN_ADDRESS must be set (the hub admin; bump_all requires its auth)}"

stellar contract invoke \
  --id "$REMITTANCE_HUB_CONTRACT_ID" \
  --source-account "$KEEPER_SECRET_KEY" \
  --network "${STELLAR_NETWORK:-testnet}" \
  -- bump_all --admin "$ADMIN_ADDRESS"
