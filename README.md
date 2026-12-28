# Townseed

> 小さな種から、ひとつの街へ。

ユーザー同士の経済活動によって街が発展する、オンライン経済シミュレーションゲームです。マイクロサービス、DDD、イベント駆動アーキテクチャを実践的に学ぶことも目的としています。

現在は **Phase 5（不動産）** までを実装しています。登録すると区画と種が配られ、畑で作物を育てて収穫できます。通貨で土地を買い、市場でほかのプレイヤーと種や収穫物を売買できます。区画の残りが少なくなると、街が広がります。買った土地は、価格を付けてほかのプレイヤーに売るか、運営に買い取ってもらえます。住宅地に家を建てると、街に住める人数が増え、住民が住む家からは家賃が入ります。商工業地に加工場を置くと、作物から加工品を作れます。店舗の棚に並べると、街の住民が安い棚から順に買います。地図には、道を歩く住民と、ほかのプレイヤーの畑、加工場、店舗、住宅が見えます。住民が欲しい物を買えると人口が増え、買えないと減ります。人口に応じて、道の景観が土の小道から噴水のある道まで4段階で変わります。

## 必要なもの

- Docker（Compose v2以降）
- Go 1.27以降
- Node.js 22.12以降（[.nvmrc](.nvmrc) の版を推奨）
- make

## 起動

```sh
nvm use         # .nvmrc のNode.jsに切り替える
make init       # .env の作成とWebの依存パッケージの導入（初回のみ）
make up         # 11のサービス、PostgreSQL、Pub/Sub Emulator、開発用IdP
make web        # Webの開発サーバー
```

<http://localhost:5173> を開き、好きなログイン名（例: `alice`）を入れると始められます。パスワードはありません。

開発環境では、栽培、製造、建築は現実の1分で終わります。標準の時間（ニンジンは1時間、小麦粉は30分など）で試すには、`.env` の `MAX_WORK_SECONDS` を空にして `make up` を実行してください。すでに始めた栽培、製造、建築の時間は変わりません。登録時の初期資金も、標準の1,000シードではなく5,000シードです（`STARTER_FUNDS`）。人口の増減などゲーム内の1日の速さは `GAME_TIME_RATE` で決まり、標準では現実の1時間です。こちらを変えるとゲーム内時間が飛ぶため、`make reset` で開発用のデータを消してから `make up` を実行してください。

| 対象 | URL | 変更する変数 |
|---|---|---|
| Web | http://localhost:5173 | |
| Farm | http://127.0.0.1:8081/readyz | `FARM_PORT` |
| Player | http://127.0.0.1:8082/readyz | `PLAYER_PORT` |
| Land | http://127.0.0.1:8083/readyz | `LAND_PORT` |
| Inventory | http://127.0.0.1:8084/readyz | `INVENTORY_PORT` |
| Wallet | http://127.0.0.1:8086/readyz | `WALLET_PORT` |
| Market | http://127.0.0.1:8087/readyz | `MARKET_PORT` |
| Production | http://127.0.0.1:8088/readyz | `PRODUCTION_PORT` |
| Shop | http://127.0.0.1:8089/readyz | `SHOP_PORT` |
| Town | http://127.0.0.1:8091/readyz | `TOWN_PORT` |
| Population | http://127.0.0.1:8092/readyz | `POPULATION_PORT` |
| Building | http://127.0.0.1:8093/readyz | `BUILDING_PORT` |
| 開発用IdP | http://127.0.0.1:8090/jwks | `DEVIDP_PORT` |
| PostgreSQL | 127.0.0.1:5432 | `POSTGRES_PORT` |
| Pub/Sub Emulator | http://127.0.0.1:8085 | `PUBSUB_PORT` |

ポートが使用中の場合は `.env` の値を変えてください。停止は `make down` で、データは残ります。

サービス用のデータベースとパスワードは `make up` が毎回そろえます。Pub/Sub Emulatorはデータを保存しないため、停止した瞬間に配信中だったイベントは失われます。更新後に `run make init` というエラーが出たら、`make init` で `.env` に新しい項目を加えてください。

## テスト

```sh
make -j4 test              # 単体テスト、契約の検査、Webのビルド（Docker不要）
make -j4 test-integration  # PostgreSQLとの結合テスト（先に make up）
make test-e2e              # 専用の環境を起動し、登録から人口の変化までと、停止からの復旧を確認
make test-browser          # 専用の環境とWebを起動し、画面の操作を確認（Google Chromeが必要）
```

`make test-e2e` と `make test-browser` は同じ専用の環境を使うため、1つずつ実行してください。`make test-browser` が失敗したときの記録は `apps/web/test-results/` に残ります。

## 構成

```text
apps/web/            React + TypeScript + Vite（browser/ は画面の操作のテスト）
services/            Goサービス（player、land、inventory、farm、wallet、market、production、shop、town、population、building）
tools/devidp/        開発用IdP（ローカル専用）
tests/e2e/           全サービスを通したテスト
contracts/           OpenAPIとイベントの契約
infrastructure/      ローカル環境の初期化スクリプト
docs/                設計ドキュメント
```

残りのサービスとTerraformのディレクトリは、実装するフェーズで追加します。

## ドキュメント

- [要件と未確定の仕様](docs/requirements.md)
- [システム概要](docs/architecture/system-overview.md)
- [コンテキストマップ](docs/architecture/context-map.md)
- [データ所有権](docs/architecture/data-ownership.md)
- [ユビキタス言語](docs/domain/ubiquitous-language.md)
- [ドメインモデル](docs/domain/domain-model.md)
- [ロードマップ](docs/roadmap.md)
- [設計判断の記録（ADR）](docs/adr/)
