# Marketサービス

出品、注文、市場価格を担当します。購入では進行役となり、Walletに代金の確保と支払いを、Inventoryに在庫の引当と移転を依頼します（[ADR 0005](../../docs/adr/0005-outbox-and-saga.md)）。

出品IDを引当のIDに、注文IDを代金の確保と移転のIDに使います。30秒たっても結果が届かない依頼は、同じIDで再送します。

- API: [contracts/openapi/market.yaml](../../contracts/openapi/market.yaml)
- イベント: [contracts/events](../../contracts/events/README.md)
- 所有データ: [データ所有権](../../docs/architecture/data-ownership.md)

マイグレーションは起動時に適用します。テストはリポジトリ直下で `make test-market` と `make integration-market` を実行します。

| 環境変数 | 内容 |
|---|---|
| `DATABASE_URL` | 専用データベースの接続文字列 |
| `PUBSUB_PROJECT` | Pub/Subのプロジェクト。ローカルでは `PUBSUB_EMULATOR_HOST` も指定する |
| `AUTH_ISSUER`、`AUTH_AUDIENCE`、`AUTH_JWKS_URL` | JWTの発行者、対象者、公開鍵の取得先 |
| `GAME_TIME_RATE` | 現実の1秒で進むゲーム内の秒数。市場価格の平均期間（ゲーム内7日間）の換算に使う |
| `PORT` | 待ち受けポート。省略時は8080 |
