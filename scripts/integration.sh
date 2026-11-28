#!/usr/bin/env bash
# Integration harness for dbdr: real servers, real round trips.
#
# Loads the book's shop fixture (book/volume-1-inside-dbdr/shop-database.sql)
# into a throwaway ClickHouse and Postgres source, dumps it every way dbdr
# supports, restores each dump into a fresh throwaway destination, and
# compares row counts, sums and (same engine) a checksum on both sides.
# See book Volume I, Chapter 8.
#
# Needs: bash, docker, go. Run from anywhere:
#
#   scripts/integration.sh            # run every case, remove containers
#   scripts/integration.sh --keep     # leave the containers up afterwards
#   scripts/integration.sh ch-sql pg-portable-ch   # run only these cases
#
# Cases: ch-sql ch-native ch-portable-ch ch-portable-pg
#        pg-native pg-portable-pg pg-portable-ch
#
# Environment overrides:
#   CH_IMAGE   ClickHouse image   (default clickhouse/clickhouse-server:26.10)
#   PG_IMAGE   Postgres image     (default postgres:17.10-alpine)
#   IT_PORT_BASE  first of 6 host ports to publish (default 39000)
#
# Containers are named dbdr-it-*; only those are ever started or removed.
# Every server listens on 127.0.0.1 only and has no TLS, so dbdr runs with
# --tls=disable and the password below is a throwaway test value.

set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
FIXTURE="$ROOT/book/volume-1-inside-dbdr/shop-database.sql"

CH_IMAGE="${CH_IMAGE:-clickhouse/clickhouse-server:26.10}"
PG_IMAGE="${PG_IMAGE:-postgres:17.10-alpine}"
BASE="${IT_PORT_BASE:-39000}"

CH_SRC_TCP=$((BASE + 0)); CH_SRC_HTTP=$((BASE + 1))
CH_DST_TCP=$((BASE + 2)); CH_DST_HTTP=$((BASE + 3))
PG_SRC=$((BASE + 4));     PG_DST=$((BASE + 5))

PASSWORD="dbdr-it-throwaway"
export DBDR_PASSWORD="$PASSWORD"

KEEP=0
CASES=()
for arg in "$@"; do
  case "$arg" in
    --keep) KEEP=1 ;;
    -h|--help) sed -n '2,27p' "$0" | sed 's/^# \{0,1\}//'; exit 0 ;;
    *) CASES+=("$arg") ;;
  esac
done
ALL_CASES=(ch-sql ch-native ch-portable-ch ch-portable-pg pg-native pg-portable-pg pg-portable-ch)
[ ${#CASES[@]} -eq 0 ] && CASES=("${ALL_CASES[@]}")
for c in "${CASES[@]}"; do
  [[ " ${ALL_CASES[*]} " == *" $c "* ]] || { echo "unknown case: $c" >&2; exit 2; }
done

WORK="$(mktemp -d "${TMPDIR:-/tmp}/dbdr-it.XXXXXX")"
CONTAINERS=(dbdr-it-ch-src dbdr-it-ch-dst dbdr-it-pg-src dbdr-it-pg-dst)

cleanup() {
  if [ "$KEEP" -eq 0 ]; then
    docker rm -f "${CONTAINERS[@]}" >/dev/null 2>&1 || true
    rm -rf "$WORK"
  else
    echo "kept containers ${CONTAINERS[*]} and work dir $WORK"
  fi
}
trap cleanup EXIT

log() { printf '\n==> %s\n' "$*"; }

# ---------------------------------------------------------------- servers

start_servers() {
  docker rm -f "${CONTAINERS[@]}" >/dev/null 2>&1 || true
  for side in src dst; do
    local tcp http
    if [ "$side" = src ]; then tcp=$CH_SRC_TCP http=$CH_SRC_HTTP; else tcp=$CH_DST_TCP http=$CH_DST_HTTP; fi
    docker run -d --name "dbdr-it-ch-$side" \
      -p "127.0.0.1:$tcp:9000" -p "127.0.0.1:$http:8123" \
      -e CLICKHOUSE_USER=default -e CLICKHOUSE_PASSWORD="$PASSWORD" \
      -e CLICKHOUSE_DEFAULT_ACCESS_MANAGEMENT=1 \
      --ulimit nofile=262144:262144 "$CH_IMAGE" >/dev/null
  done
  docker run -d --name dbdr-it-pg-src -p "127.0.0.1:$PG_SRC:5432" \
    -e POSTGRES_PASSWORD="$PASSWORD" "$PG_IMAGE" >/dev/null
  docker run -d --name dbdr-it-pg-dst -p "127.0.0.1:$PG_DST:5432" \
    -e POSTGRES_PASSWORD="$PASSWORD" "$PG_IMAGE" >/dev/null

  for c in dbdr-it-ch-src dbdr-it-ch-dst; do wait_for "$c" ch_q "$c" "SELECT 1"; done
  for c in dbdr-it-pg-src dbdr-it-pg-dst; do wait_for "$c" pg_q "$c" postgres "SELECT 1"; done
}

wait_for() {
  local name="$1"; shift
  for _ in $(seq 1 60); do
    if "$@" >/dev/null 2>&1; then return 0; fi
    sleep 1
  done
  echo "server $name did not become ready" >&2
  docker logs "$name" 2>&1 | tail -20 >&2
  exit 1
}

# ch_q <container> <query>    -- one value per line, tab-separated
ch_q() { docker exec -i "$1" clickhouse-client --password "$PASSWORD" --query "$2"; }
# ch_multi <container> < file
ch_multi() { docker exec -i "$1" clickhouse-client --password "$PASSWORD" --multiquery; }
# pg_q <container> <database> <query>
pg_q() { docker exec -i "$1" psql -X -v ON_ERROR_STOP=1 -U postgres -d "$2" -Atc "$3"; }

# ---------------------------------------------------------------- fixture

load_fixture() {
  log "loading the shop fixture"
  # The fixture holds both halves; split it at the Postgres banner.
  awk '/^-- Postgres$/{exit} {print}' "$FIXTURE" | sed '$d' > "$WORK/shop-clickhouse.sql"
  awk 'p{print} /^-- Postgres$/{p=1}' "$FIXTURE" | sed '1d' > "$WORK/shop-postgres.sql"
  ch_multi dbdr-it-ch-src < "$WORK/shop-clickhouse.sql"
  docker exec -i dbdr-it-pg-src psql -X -q -v ON_ERROR_STOP=1 -U postgres -d postgres \
    < "$WORK/shop-postgres.sql" >/dev/null
}

# ---------------------------------------------------------------- dbdr

build_dbdr() {
  log "building dbdr"
  (cd "$ROOT" && go build -o "$WORK/dbdr" ./cmd/dbdr)
}

# dbdr wrappers: every server here is local and has no TLS.
dbdr_ch_src() { "$WORK/dbdr" -un=default -pn="$CH_SRC_TCP" --http-port="$CH_SRC_HTTP" --tls=disable "$@"; }
dbdr_pg_src() { "$WORK/dbdr" -e=postgres -un=postgres -pn="$PG_SRC" --tls=disable "$@"; }
restore_ch_dst() { "$WORK/dbdr" restore -un=default -pn="$CH_DST_TCP" --http-port="$CH_DST_HTTP" --tls=disable "$@"; }
restore_pg_dst() { "$WORK/dbdr" restore -e=postgres -un=postgres -pn="$PG_DST" --tls=disable "$@"; }

reset_destinations() {
  ch_q dbdr-it-ch-dst "DROP DATABASE IF EXISTS shop SYNC" >/dev/null
  pg_q dbdr-it-pg-dst postgres "DROP DATABASE IF EXISTS shop WITH (FORCE)" >/dev/null
}

# ---------------------------------------------------------------- totals
#
# Each "totals" function prints name=value lines, one per total, so a
# mismatch names exactly which total is wrong.

# Same-engine ClickHouse: counts, sums, and a whole-table checksum.
ch_totals_full() {
  ch_q "$1" "
    SELECT 'products.count', toString(count()) FROM shop.products
    UNION ALL SELECT 'products.checksum', toString(sum(cityHash64(*))) FROM shop.products
    UNION ALL SELECT 'orders.count', toString(count()) FROM shop.orders
    UNION ALL SELECT 'orders.units', toString(sum(qty)) FROM shop.orders
    UNION ALL SELECT 'orders.null_customers', toString(countIf(customer IS NULL)) FROM shop.orders
    UNION ALL SELECT 'orders.checksum', toString(sum(cityHash64(*))) FROM shop.orders
    UNION ALL SELECT 'daily_units.days', toString(uniqExact(day)) FROM shop.daily_units
    UNION ALL SELECT 'daily_units.units', toString(sum(units)) FROM shop.daily_units
    UNION ALL SELECT 'big_orders.count', toString(count()) FROM shop.big_orders
  " | tr '\t' '=' | sort
}

# ClickHouse source as seen through the portable format: values only,
# since column types change on the way through another engine.
ch_totals_portable() {
  ch_q "$1" "
    SELECT 'products.count', toString(count()) FROM shop.products
    UNION ALL SELECT 'products.price_sum', toString(sum(price)) FROM shop.products
    UNION ALL SELECT 'orders.count', toString(count()) FROM shop.orders
    UNION ALL SELECT 'orders.units', toString(sum(qty)) FROM shop.orders
    UNION ALL SELECT 'orders.id_sum', toString(sum(id)) FROM shop.orders
    UNION ALL SELECT 'orders.null_customers', toString(countIf(customer IS NULL)) FROM shop.orders
    UNION ALL SELECT 'daily_units.days', toString(uniqExact(day)) FROM shop.daily_units
    UNION ALL SELECT 'daily_units.units', toString(sum(units)) FROM shop.daily_units
  " | tr '\t' '=' | sort
}

pg_totals_portable_from_ch() {
  pg_q "$1" shop "
    SELECT 'products.count=' || count(*) FROM products
    UNION ALL SELECT 'products.price_sum=' || trim_scale(sum(price)) FROM products
    UNION ALL SELECT 'orders.count=' || count(*) FROM orders
    UNION ALL SELECT 'orders.units=' || sum(qty) FROM orders
    UNION ALL SELECT 'orders.id_sum=' || sum(id) FROM orders
    UNION ALL SELECT 'orders.null_customers=' || count(*) FILTER (WHERE customer IS NULL) FROM orders
    UNION ALL SELECT 'daily_units.days=' || count(DISTINCT day) FROM daily_units
    UNION ALL SELECT 'daily_units.units=' || sum(units) FROM daily_units
  " | sort
}

# Same-engine Postgres: counts, sums, an md5 over ordered rows, and the
# sequence/identity counters (the next id must not collide).
pg_totals_full() {
  pg_q "$1" shop "
    SELECT 'products.count=' || count(*) FROM products
    UNION ALL SELECT 'products.checksum=' || md5(string_agg(t::text, '|' ORDER BY id)) FROM products t
    UNION ALL SELECT 'customers.count=' || count(*) FROM customers
    UNION ALL SELECT 'customers.checksum=' || md5(string_agg(t::text, '|' ORDER BY id)) FROM customers t
    UNION ALL SELECT 'orders.count=' || count(*) FROM orders
    UNION ALL SELECT 'orders.units=' || sum(qty) FROM orders
    UNION ALL SELECT 'orders.checksum=' || md5(string_agg(t::text, '|' ORDER BY id)) FROM orders t
    UNION ALL SELECT 'daily_units.days=' || count(*) FROM daily_units
    UNION ALL SELECT 'daily_units.units=' || sum(units) FROM daily_units
    UNION ALL SELECT 'big_orders.count=' || count(*) FROM big_orders
    UNION ALL SELECT 'seq.products=' || last_value FROM products_id_seq
    UNION ALL SELECT 'seq.orders=' || last_value FROM orders_id_seq
    UNION ALL SELECT 'seq.customers=' || last_value FROM customers_id_seq
  " | sort
}

# Postgres source as seen through the portable format. Portable moves
# tables and rows, not views, so only tables are compared.
pg_totals_portable() {
  pg_q "$1" shop "
    SELECT 'products.count=' || count(*) FROM products
    UNION ALL SELECT 'products.price_sum=' || trim_scale(sum(price)) FROM products
    UNION ALL SELECT 'customers.count=' || count(*) FROM customers
    UNION ALL SELECT 'customers.id_sum=' || sum(id) FROM customers
    UNION ALL SELECT 'orders.count=' || count(*) FROM orders
    UNION ALL SELECT 'orders.units=' || sum(qty) FROM orders
    UNION ALL SELECT 'orders.id_sum=' || sum(id) FROM orders
    UNION ALL SELECT 'orders.customer_id_sum=' || sum(customer_id) FROM orders
    UNION ALL SELECT 'orders.epoch_sum=' || sum(extract(epoch FROM placed_at))::bigint FROM orders
  " | sort
}

ch_totals_portable_from_pg() {
  ch_q "$1" "
    SELECT 'products.count', toString(count()) FROM shop.products
    UNION ALL SELECT 'products.price_sum', toString(sum(price)) FROM shop.products
    UNION ALL SELECT 'customers.count', toString(count()) FROM shop.customers
    UNION ALL SELECT 'customers.id_sum', toString(sum(id)) FROM shop.customers
    UNION ALL SELECT 'orders.count', toString(count()) FROM shop.orders
    UNION ALL SELECT 'orders.units', toString(sum(qty)) FROM shop.orders
    UNION ALL SELECT 'orders.id_sum', toString(sum(id)) FROM shop.orders
    UNION ALL SELECT 'orders.customer_id_sum', toString(sum(customer_id)) FROM shop.orders
    UNION ALL SELECT 'orders.epoch_sum', toString(sum(toUnixTimestamp(placed_at))) FROM shop.orders
  " | tr '\t' '=' | sort
}

# The fixture's documented totals (book, Chapter 8). Checked on the
# sources so a broken fixture load can't pass as a matching round trip.
check_fixture_totals() {
  local got
  got="$(ch_q dbdr-it-ch-src "SELECT count(), sum(qty), uniqExact(order_date), uniqExact(product_id), uniqExact(customer) FROM shop.orders" | tr '\t' ' ')"
  expect_eq "fixture (clickhouse) orders/units/days/products/customers" "250000 1749985 250 4 500" "$got"
  got="$(pg_q dbdr-it-pg-src shop "SELECT count(*) || ' ' || sum(qty) || ' ' || count(DISTINCT placed_at::date) || ' ' || count(DISTINCT product_id) || ' ' || count(DISTINCT customer_id) FROM orders")"
  expect_eq "fixture (postgres) orders/units/days/products/customers" "250000 1749985 250 4 500" "$got"
}

FAILED=()
PASSED=()

expect_eq() {
  if [ "$2" != "$3" ]; then
    echo "FAIL $1: expected [$2], got [$3]" >&2
    return 1
  fi
}

# compare <case> <source totals> <destination totals>
compare() {
  local name="$1" want="$2" got="$3"
  if [ "$want" = "$got" ]; then
    echo "ok   $name ($(echo "$want" | wc -l | tr -d ' ') totals match)"
    return 0
  fi
  echo "FAIL $name: totals differ (< source, > destination):" >&2
  diff <(echo "$want") <(echo "$got") | grep '^[<>]' >&2 || true
  return 1
}

# ---------------------------------------------------------------- cases

case_ch-sql() {
  dbdr_ch_src -db=shop --split-insert-size=10000 -o="$WORK/ch.sql"
  ch_multi dbdr-it-ch-dst < "$WORK/ch.sql"
  compare ch-sql "$(ch_totals_full dbdr-it-ch-src)" "$(ch_totals_full dbdr-it-ch-dst)"
}

case_ch-native() {
  dbdr_ch_src -db=shop --only=schema -o="$WORK/ch_schema.sql"
  dbdr_ch_src -db=shop --only=data -fmt=native --fetch-batch-size=50000 -o="$WORK/ch_data.zip"
  restore_ch_dst -s="$WORK/ch_schema.sql" -d="$WORK/ch_data.zip"
  compare ch-native "$(ch_totals_full dbdr-it-ch-src)" "$(ch_totals_full dbdr-it-ch-dst)"
}

ch_portable_dump() {
  dbdr_ch_src -db=shop --only=schema -fmt=portable -o="$WORK/ch.dbschema"
  dbdr_ch_src -db=shop --only=data -fmt=portable -o="$WORK/ch.dbdata"
}

case_ch-portable-ch() {
  ch_portable_dump
  restore_ch_dst -s="$WORK/ch.dbschema" -d="$WORK/ch.dbdata"
  compare ch-portable-ch "$(ch_totals_portable dbdr-it-ch-src)" "$(ch_totals_portable dbdr-it-ch-dst)"
}

case_ch-portable-pg() {
  ch_portable_dump
  restore_pg_dst -s="$WORK/ch.dbschema" -d="$WORK/ch.dbdata"
  compare ch-portable-pg "$(ch_totals_portable dbdr-it-ch-src)" "$(pg_totals_portable_from_ch dbdr-it-pg-dst)"
}

case_pg-native() {
  dbdr_pg_src -db=shop --only=schema -o="$WORK/pg_schema.sql"
  dbdr_pg_src -db=shop --only=data -fmt=native -o="$WORK/pg_data.zip"
  restore_pg_dst -s="$WORK/pg_schema.sql" -d="$WORK/pg_data.zip"
  compare pg-native "$(pg_totals_full dbdr-it-pg-src)" "$(pg_totals_full dbdr-it-pg-dst)"
}

pg_portable_dump() {
  dbdr_pg_src -db=shop --only=schema -fmt=portable -o="$WORK/pg.dbschema"
  dbdr_pg_src -db=shop --only=data -fmt=portable -o="$WORK/pg.dbdata"
}

case_pg-portable-pg() {
  pg_portable_dump
  restore_pg_dst -s="$WORK/pg.dbschema" -d="$WORK/pg.dbdata"
  compare pg-portable-pg "$(pg_totals_portable dbdr-it-pg-src)" "$(pg_totals_portable dbdr-it-pg-dst)"
}

case_pg-portable-ch() {
  pg_portable_dump
  restore_ch_dst -s="$WORK/pg.dbschema" -d="$WORK/pg.dbdata"
  compare pg-portable-ch "$(pg_totals_portable dbdr-it-pg-src)" "$(ch_totals_portable_from_pg dbdr-it-ch-dst)"
}

# ---------------------------------------------------------------- main

build_dbdr
log "starting servers ($CH_IMAGE, $PG_IMAGE) on 127.0.0.1:$BASE-$((BASE + 5))"
start_servers
load_fixture
check_fixture_totals

for c in "${CASES[@]}"; do
  log "case $c"
  reset_destinations
  # Each case runs in a subshell with errexit on, so a dump or restore
  # that errors fails that case and the run carries on with the next.
  # (Not inside an `if`: bash ignores errexit in a condition.)
  set +e
  ( set -e; "case_$c" )
  rc=$?
  set -e
  if [ $rc -eq 0 ]; then PASSED+=("$c"); else FAILED+=("$c"); fi
done

echo
echo "passed: ${#PASSED[@]}  failed: ${#FAILED[@]}"
if [ ${#FAILED[@]} -gt 0 ]; then
  echo "failed cases: ${FAILED[*]}" >&2
  exit 1
fi
