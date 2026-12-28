# Buildingサービス

住宅の建築と、住民が払う家賃を担当します。建築費と家賃の確保と支払いは、Walletに依頼します（[ADR 0021](../../docs/adr/0021-housing.md)）。

住宅のIDを建築費の確保のIDに、家賃の支払いのIDを住民の代金の確保のIDに使います。代金を確保した時点から3日を数え、1秒ごとに期限を過ぎた住宅を探して完成させます。建築の開始、完成、撤去は `building.house_updated` で知らせます。

Populationから1日に1回、日付と人口を付けた家賃の依頼が届きます。その日の始まりまでに完成した住宅を、参考地価の高い順、同じなら完成が早い順に並べ、人口÷15軒の所有者に20シードずつ払います。残りは空き家で、家賃は発生しません。すべての家で払えるかどうかが決まると、合計を答えます。30秒たっても結果が届かない依頼は、同じIDで再送します。

住宅の所有者は、区画の複製から決めます。区画が売買されている間は建築を断り、運営が買い取った区画の住宅は撤去します（[ADR 0017](../../docs/adr/0017-land-resale.md)）。

- API: [contracts/openapi/building.yaml](../../contracts/openapi/building.yaml)
- イベント: [contracts/events](../../contracts/events/README.md)
- 所有データ: [データ所有権](../../docs/architecture/data-ownership.md)

マイグレーションは起動時に適用します。テストはリポジトリ直下で `make test-building` と `make integration-building` を実行します。

| 環境変数 | 内容 |
|---|---|
| `DATABASE_URL` | 専用データベースの接続文字列 |
| `PUBSUB_PROJECT` | Pub/Subのプロジェクト。ローカルでは `PUBSUB_EMULATOR_HOST` も指定する |
| `AUTH_ISSUER`、`AUTH_AUDIENCE`、`AUTH_JWKS_URL` | JWTの発行者、対象者、公開鍵の取得先 |
| `GAME_EPOCH` | ゲーム内の起点に対応する現実時刻（RFC 3339） |
| `GAME_TIME_RATE` | 現実の1秒で進むゲーム内の秒数。24で現実の1時間がゲーム内の1日 |
| `MAX_WORK_SECONDS` | 建築にかかる現実の秒数の上限。動作確認を早く終えるために使う。省略時は上限なし |
| `PORT` | 待ち受けポート。省略時は8080 |
