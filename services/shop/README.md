# Shopサービス

店舗の設置、棚への陳列、街の客への販売を担当します。設置の代金と売り上げはWallet、商品の引当と出庫はInventoryに依頼します（[ADR 0009](../../docs/adr/0009-production-and-shop.md)、[ADR 0012](../../docs/adr/0012-shop-sales.md)）。

店舗のIDを代金の確保のIDに、陳列のIDを引当のIDに、販売のIDを出庫と支払いのIDに使います。ゲーム内の日付が変わった棚を1秒ごとにDBから探して売るため、停止中に過ぎた日の分も復旧後に処理されます。30秒たっても結果が届かない依頼は、同じIDで再送します。

- API: [contracts/openapi/shop.yaml](../../contracts/openapi/shop.yaml)
- イベント: [contracts/events](../../contracts/events/README.md)
- 所有データ: [データ所有権](../../docs/architecture/data-ownership.md)

マイグレーションは起動時に適用します。テストはリポジトリ直下で `make test-shop` と `make integration-shop` を実行します。

| 環境変数 | 内容 |
|---|---|
| `DATABASE_URL` | 専用データベースの接続文字列 |
| `PUBSUB_PROJECT` | Pub/Subのプロジェクト。ローカルでは `PUBSUB_EMULATOR_HOST` も指定する |
| `AUTH_ISSUER`、`AUTH_AUDIENCE`、`AUTH_JWKS_URL` | JWTの発行者、対象者、公開鍵の取得先 |
| `GAME_EPOCH` | ゲーム内の起点に対応する現実時刻（RFC 3339） |
| `GAME_TIME_RATE` | 現実の1秒で進むゲーム内の秒数。24で現実の1時間がゲーム内の1日 |
| `PORT` | 待ち受けポート。省略時は8080 |
