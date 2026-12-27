# Inventoryサービス

在庫と入出庫の履歴を担当します。種の初期付与、種まき用の出庫、収穫物の入庫を、イベントを受けて行います。出品などのための引当、プレイヤー間の移転、解除の依頼は `inventory-commands` トピックで受けます（[ADR 0008](../../docs/adr/0008-inventory-reservations.md)）。製造などのために、複数の品目をまとめた出庫と、完成品の入庫の依頼も受けます（[ADR 0010](../../docs/adr/0010-inventory-issue-and-receipt.md)）。店舗で売れた商品は、引当から直接出庫します（[ADR 0012](../../docs/adr/0012-shop-sales.md)）。

- API: [contracts/openapi/inventory.yaml](../../contracts/openapi/inventory.yaml)
- イベント: [contracts/events](../../contracts/events/README.md)
- 所有データ: [データ所有権](../../docs/architecture/data-ownership.md)

マイグレーションは起動時に適用します。テストはリポジトリ直下で `make test-inventory` と `make integration-inventory` を実行します。

| 環境変数 | 内容 |
|---|---|
| `DATABASE_URL` | 専用データベースの接続文字列 |
| `PUBSUB_PROJECT` | Pub/Subのプロジェクト。ローカルでは `PUBSUB_EMULATOR_HOST` も指定する |
| `AUTH_ISSUER`、`AUTH_AUDIENCE`、`AUTH_JWKS_URL` | JWTの発行者、対象者、公開鍵の取得先 |
| `PORT` | 待ち受けポート。省略時は8080 |
