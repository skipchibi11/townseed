# Populationサービス

街の人口、満足度、需要を担当します（[ADR 0013](../../docs/adr/0013-population-and-town.md)）。住民ひとりひとりの記録は持ちません。

1秒ごとに、ゲーム内の日付が変わったかを確かめ、日ごとの記録を1つずつ加えます。停止中に過ぎた日も、復旧後に1回ずつ処理します。新しい日が始まると、住民への通貨の発行をWalletに依頼します（[ADR 0015](../../docs/adr/0015-residents-account.md)）。30秒たっても結果が届かない依頼は、同じIDで再送します。

人口の増減は、前の日の買い物の記録から決まります。買い物の依頼はShopの変更とあわせて加えるため、それまでは記録がなく、人口は変わりません。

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
