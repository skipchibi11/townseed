# Productionサービス

加工場の設置と、加工品の製造を担当します。設置の代金はWallet、材料の出庫と完成品の入庫はInventoryに依頼します（[ADR 0009](../../docs/adr/0009-production-and-shop.md)、[ADR 0010](../../docs/adr/0010-inventory-issue-and-receipt.md)）。

加工場のIDを代金の確保のIDに、製造のIDを出庫と入庫のIDに使います。期限を過ぎた製造を1秒ごとにDBから探して完成させるため、停止中に過ぎた分も復旧後に処理されます。30秒たっても結果が届かない依頼は、同じIDで再送します。

加工場の所有者は、区画の複製から決めます。区画が売買されている間は設置と製造を断り、運営が買い取った区画の加工場は撤去します（[ADR 0017](../../docs/adr/0017-land-resale.md)）。

- API: [contracts/openapi/production.yaml](../../contracts/openapi/production.yaml)
- イベント: [contracts/events](../../contracts/events/README.md)
- 所有データ: [データ所有権](../../docs/architecture/data-ownership.md)

マイグレーションは起動時に適用します。テストはリポジトリ直下で `make test-production` と `make integration-production` を実行します。

| 環境変数 | 内容 |
|---|---|
| `DATABASE_URL` | 専用データベースの接続文字列 |
| `PUBSUB_PROJECT` | Pub/Subのプロジェクト。ローカルでは `PUBSUB_EMULATOR_HOST` も指定する |
| `AUTH_ISSUER`、`AUTH_AUDIENCE`、`AUTH_JWKS_URL` | JWTの発行者、対象者、公開鍵の取得先 |
| `GAME_EPOCH` | ゲーム内の起点に対応する現実時刻（RFC 3339） |
| `GAME_TIME_RATE` | 現実の1秒で進むゲーム内の秒数。24で現実の1時間がゲーム内の1日 |
| `MAX_WORK_SECONDS` | 製造にかかる現実の秒数の上限。動作確認を早く終えるために使う。省略時は上限なし |
| `PORT` | 待ち受けポート。省略時は8080 |
