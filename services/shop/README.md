# Shopサービス

店舗の設置、棚への陳列、住民への販売を担当します。設置の代金と売り上げはWallet、商品の引当と出庫はInventoryに依頼します（[ADR 0009](../../docs/adr/0009-production-and-shop.md)、[ADR 0012](../../docs/adr/0012-shop-sales.md)、[ADR 0016](../../docs/adr/0016-residents-purchases.md)）。

店舗のIDを代金の確保のIDに、陳列のIDを引当のIDに、販売のIDを住民の代金の確保と出庫のIDに使います。Populationから買い物の依頼が届くと、街全体で安い棚から順に、同じ価格なら参考地価の高い区画の店舗から売り（[ADR 0020](../../docs/adr/0020-reference-price.md)）、代金を確保できた数を答えます。代金の10%は売上税で、販売ごとに計算してWalletに回収を依頼します（[ADR 0019](../../docs/adr/0019-sales-tax.md)）。30秒たっても結果が届かない依頼は、同じIDで再送します。

店舗の所有者は、区画の複製から決めます。区画が売買されている間は設置と陳列を断り、運営が買い取った区画の店舗は撤去します（[ADR 0017](../../docs/adr/0017-land-resale.md)）。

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
