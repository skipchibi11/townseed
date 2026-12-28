# Populationサービス

街の人口、満足度、需要を担当します（[ADR 0013](../../docs/adr/0013-population-and-town.md)）。住民ひとりひとりの記録は持ちません。人口の上限は、所有者のいる区画と、完成した住宅の数で決まります。空き家も数え、運営が買い取った区画と撤去した住宅は数えません。

新しい日が始まると、その日の人口をTownに知らせ、住民への通貨の発行をWalletに依頼します（[ADR 0015](../../docs/adr/0015-residents-account.md)）。発行が終わると、その日の家賃をBuildingに依頼します（[ADR 0021](../../docs/adr/0021-housing.md)）。家賃の結果が届くと、過ぎた時間の分の買い物をまとめてShopに依頼します。1日分の結果がそろうと、買えた割合から次の日の人口を決めます。結果が届いたときと1秒ごとに、進められるかを確かめ、停止中に過ぎた日も1日ずつ処理します（[ADR 0016](../../docs/adr/0016-residents-purchases.md)）。30秒たっても結果が届かない依頼は、同じIDで再送します。

- API: [contracts/openapi/population.yaml](../../contracts/openapi/population.yaml)
- イベント: [contracts/events](../../contracts/events/README.md)
- 所有データ: [データ所有権](../../docs/architecture/data-ownership.md)

マイグレーションは起動時に適用します。テストはリポジトリ直下で `make test-population` と `make integration-population` を実行します。

| 環境変数 | 内容 |
|---|---|
| `DATABASE_URL` | 専用データベースの接続文字列 |
| `PUBSUB_PROJECT` | Pub/Subのプロジェクト。ローカルでは `PUBSUB_EMULATOR_HOST` も指定する |
| `AUTH_ISSUER`、`AUTH_AUDIENCE`、`AUTH_JWKS_URL` | JWTの発行者、対象者、公開鍵の取得先 |
| `GAME_EPOCH` | ゲーム内の起点に対応する現実時刻（RFC 3339） |
| `GAME_TIME_RATE` | 現実の1秒で進むゲーム内の秒数。24で現実の1時間がゲーム内の1日 |
| `PORT` | 待ち受けポート。省略時は8080 |
