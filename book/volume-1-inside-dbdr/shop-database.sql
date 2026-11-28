-- The shop database: the running example for Hacking dbdr.
--
-- The same small business is modelled twice, once per engine, so that
-- every chapter can dump from one and restore into the other. Each half
-- is deliberately small, but it includes every kind of object dbdr has
-- to think hard about: a view of a table, a materialized view with a TO
-- target, a sort key built from more than one column, a Nullable column,
-- a 64-bit unsigned id, a SERIAL sequence, an IDENTITY column, a foreign
-- key chain, and a Postgres materialized view.
--
-- Load the ClickHouse half with:
--   clickhouse client --multiquery < shop-clickhouse.sql
-- Load the Postgres half with:
--   psql -U postgres -f shop-postgres.sql
-- (Split this file at the "Postgres" banner below, or paste each half.)

-- ===================================================================
-- ClickHouse
-- ===================================================================

CREATE DATABASE IF NOT EXISTS shop;

CREATE TABLE shop.products
(
    id    UInt32,
    name  String,
    price Decimal(10, 2)
)
ENGINE = MergeTree
ORDER BY id;

CREATE TABLE shop.orders
(
    id         UInt64,
    order_date Date,
    product_id UInt32,
    qty        UInt16,
    customer   Nullable(String)
)
ENGINE = MergeTree
ORDER BY (product_id, order_date, id);

-- Written to by the materialized view below, never by hand.
CREATE TABLE shop.daily_units
(
    day   Date,
    units UInt64
)
ENGINE = SummingMergeTree
ORDER BY day;

CREATE MATERIALIZED VIEW shop.daily_units_mv TO shop.daily_units AS
SELECT order_date AS day, sum(qty) AS units
FROM shop.orders
GROUP BY day;

CREATE VIEW shop.big_orders AS
SELECT * FROM shop.orders WHERE qty >= 10;

INSERT INTO shop.products VALUES
    (1, 'Sourdough loaf', 6.50),
    (2, 'Croissant', 2.75),
    (3, 'Rye bread', 5.25),
    (4, 'Cinnamon roll', 3.40);

-- 250,000 orders: enough that the default --fetch-batch-size of 100,000
-- splits the table into several chunks.
INSERT INTO shop.orders
SELECT
    number + 1                                   AS id,
    toDate('2026-01-01') + intDiv(number, 1000)  AS order_date,
    (number % 4) + 1                             AS product_id,
    (number % 13) + 1                            AS qty,
    if(number % 7 = 0, NULL, concat('c', toString(number % 500))) AS customer
FROM numbers(250000);

-- ===================================================================
-- Postgres
-- ===================================================================

CREATE DATABASE shop;
\c shop

CREATE TABLE products (
    id    SERIAL PRIMARY KEY,
    name  TEXT NOT NULL,
    price NUMERIC(10, 2) NOT NULL
);

CREATE TABLE customers (
    id    BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    email TEXT NOT NULL UNIQUE
);

CREATE TABLE orders (
    id          BIGSERIAL PRIMARY KEY,
    customer_id BIGINT NOT NULL REFERENCES customers (id),
    product_id  INTEGER NOT NULL REFERENCES products (id),
    qty         SMALLINT NOT NULL,
    placed_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE VIEW big_orders AS
SELECT * FROM orders WHERE qty >= 10;

CREATE MATERIALIZED VIEW daily_units AS
SELECT date_trunc('day', placed_at) AS day, sum(qty) AS units
FROM orders
GROUP BY 1;

INSERT INTO products (name, price) VALUES
    ('Sourdough loaf', 6.50),
    ('Croissant', 2.75),
    ('Rye bread', 5.25),
    ('Cinnamon roll', 3.40);

INSERT INTO customers (email)
SELECT 'c' || g || '@example.com' FROM generate_series(1, 500) AS g;

INSERT INTO orders (customer_id, product_id, qty, placed_at)
SELECT (g % 500) + 1,
       (g % 4) + 1,
       (g % 13) + 1,
       timestamptz '2026-01-01 00:00:00+00' + (g / 1000) * interval '1 day'
FROM generate_series(0, 249999) AS g;

REFRESH MATERIALIZED VIEW daily_units;
ANALYZE;
