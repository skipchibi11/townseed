# .env があれば、Composeと同じ値を結合テストでも使う
-include .env

SERVICES := player land inventory farm wallet market production shop town population building
POSTGRES_PORT ?= 5432
CREATE_DATABASES := exec -T postgres sh /docker-entrypoint-initdb.d/01-create-service-databases.sh
E2E_COMPOSE := docker compose --project-name townseed-e2e --env-file tests/e2e/e2e.env

.PHONY: help init up down reset logs web test test-web test-tools test-integration test-e2e test-browser \
	$(SERVICES:%=test-%) $(SERVICES:%=integration-%)

help: ## コマンド一覧を表示する
	@grep -hE '^[a-z0-9-]+:.*##' Makefile | awk -F ':.*## ' '{printf "%-18s %s\n", $$1, $$2}'

init: ## .env に足りない項目を加え、Webの依存パッケージを入れる
	@touch .env && awk -F= '!/^[A-Z]/ { next } FILENAME == ".env" { have[$$1]=1; next } !($$1 in have)' .env .env.example > .env.missing \
		&& cat .env.missing >> .env && rm .env.missing
	cd apps/web && npm ci

up: ## バックエンドをすべて起動する
	docker compose up --detach --wait postgres
	docker compose $(CREATE_DATABASES)
	docker compose up --build --detach --wait

down: ## コンテナを停止する（データは残る）
	docker compose down

reset: ## コンテナを停止し、開発用のデータをすべて消す
	docker compose down --volumes

logs: ## コンテナのログを表示する
	docker compose logs --follow

web: ## Webの開発サーバーを起動する
	cd apps/web && npm run dev

test: $(SERVICES:%=test-%) test-tools test-web ## 外部依存のないテストをすべて実行する（-j4で並列）

$(SERVICES:%=test-%): test-%:
	cd services/$* && test -z "$$(gofmt -l .)" && go vet -tags integration ./... && go test -race ./...

test-tools:
	cd tools/devidp && test -z "$$(gofmt -l .)" && go vet ./...
	cd tests/e2e && test -z "$$(gofmt -l .)" && go vet -tags e2e ./...

test-web: ## Webの型検査、テスト、ビルド
	cd apps/web && npm run typecheck && npm test && npm run build

test-integration: $(SERVICES:%=integration-%) ## 起動中のPostgreSQLを使う結合テスト（先に make up、-j4で並列）

integration-player: DB_PASSWORD = $(PLAYER_DB_PASSWORD)
integration-land: DB_PASSWORD = $(LAND_DB_PASSWORD)
integration-inventory: DB_PASSWORD = $(INVENTORY_DB_PASSWORD)
integration-farm: DB_PASSWORD = $(FARM_DB_PASSWORD)
integration-wallet: DB_PASSWORD = $(WALLET_DB_PASSWORD)
integration-market: DB_PASSWORD = $(MARKET_DB_PASSWORD)
integration-production: DB_PASSWORD = $(PRODUCTION_DB_PASSWORD)
integration-shop: DB_PASSWORD = $(SHOP_DB_PASSWORD)
integration-town: DB_PASSWORD = $(TOWN_DB_PASSWORD)
integration-population: DB_PASSWORD = $(POPULATION_DB_PASSWORD)
integration-building: DB_PASSWORD = $(BUILDING_DB_PASSWORD)
$(SERVICES:%=integration-%): integration-%:
	@cd services/$* && TEST_DATABASE_URL='postgres://$*:$(DB_PASSWORD)@127.0.0.1:$(POSTGRES_PORT)/$*_test?sslmode=disable' \
		go test -race -count=1 -tags integration ./tests/

# 専用の環境を起動して$(1)を実行し、成否にかかわらず片付ける
define with_e2e
	@$(E2E_COMPOSE) down --volumes >/dev/null 2>&1; \
	$(E2E_COMPOSE) up --build --detach --wait --quiet-pull && ($(1)); status=$$?; \
	if [ $$status -ne 0 ]; then $(E2E_COMPOSE) logs --tail 50; fi; \
	$(E2E_COMPOSE) down --volumes; exit $$status
endef

test-e2e: ## 専用の環境を起動し、登録から人口の変化までと、停止からの復旧を確認する
	$(call with_e2e,cd tests/e2e && go test -count=1 -timeout 25m -tags e2e -v ./...)

test-browser: ## 専用の環境とWebを起動し、Google Chromeで画面の操作を確認する（test-e2eと同時に実行しない）
	$(call with_e2e,set -a && . ./tests/e2e/e2e.env && set +a && cd apps/web && npm run test:browser)
