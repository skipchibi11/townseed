#!/bin/sh
# サービスごとに専用のロールとデータベースを作り、他サービスからの接続を拒否する。
# `make up` のたびに実行され、足りないものだけを作る。
set -eu

create_service_db() {
  psql -q -v ON_ERROR_STOP=1 --username postgres -v name="$1" -v password="$2" <<'SQL'
SELECT format('CREATE ROLE %I LOGIN', :'name')
WHERE NOT EXISTS (SELECT FROM pg_roles WHERE rolname = :'name') \gexec
ALTER ROLE :"name" PASSWORD :'password';

-- <name>_test は結合テスト専用。テストのたびに空にする
SELECT format('CREATE DATABASE %I OWNER %I', db, :'name')
FROM unnest(ARRAY[:'name', :'name' || '_test']) AS db
WHERE NOT EXISTS (SELECT FROM pg_database WHERE datname = db) \gexec
SELECT format('REVOKE ALL ON DATABASE %I FROM PUBLIC', db)
FROM unnest(ARRAY[:'name', :'name' || '_test']) AS db \gexec
SQL
}

psql -q -v ON_ERROR_STOP=1 --username postgres -c 'REVOKE CONNECT ON DATABASE postgres FROM PUBLIC'

create_service_db player "$PLAYER_DB_PASSWORD"
create_service_db land "$LAND_DB_PASSWORD"
create_service_db inventory "$INVENTORY_DB_PASSWORD"
create_service_db farm "$FARM_DB_PASSWORD"
create_service_db wallet "$WALLET_DB_PASSWORD"
create_service_db market "$MARKET_DB_PASSWORD"
create_service_db production "$PRODUCTION_DB_PASSWORD"
create_service_db shop "$SHOP_DB_PASSWORD"
create_service_db town "$TOWN_DB_PASSWORD"
create_service_db population "$POPULATION_DB_PASSWORD"
create_service_db building "$BUILDING_DB_PASSWORD"
