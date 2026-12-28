# Farmサービス

農地での栽培、成長、収穫を担当します。種の有無はInventoryに確認するため、種まきの結果は非同期に確定します。

畑の所有者は、区画の複製から決めます。区画が売買されている間は畑作りと種まきを断り、運営が買い取った区画の畑は撤去します（[ADR 0017](../../docs/adr/0017-land-resale.md)）。

- API: [contracts/openapi/farm.yaml](../../contracts/openapi/farm.yaml)
- イベント: [contracts/events](../../contracts/events/README.md)
- 所有データ: [データ所有権](../../docs/architecture/data-ownership.md)

マイグレーションは起動時に適用します。テストはリポジトリ直下で `make test-farm` と `make integration-farm` を実行します。

| 環境変数 | 内容 |
|---|---|
| `DATABASE_URL` | 専用データベースの接続文字列 |
| `PUBSUB_PROJECT` | Pub/Subのプロジェクト。ローカルでは `PUBSUB_EMULATOR_HOST` も指定する |
| `AUTH_ISSUER`、`AUTH_AUDIENCE`、`AUTH_JWKS_URL` | JWTの発行者、対象者、公開鍵の取得先 |
| `GAME_EPOCH` | ゲーム内の起点に対応する現実時刻（RFC 3339） |
| `GAME_TIME_RATE` | 現実の1秒で進むゲーム内の秒数。24で現実の1時間がゲーム内の1日 |
| `MAX_WORK_SECONDS` | 栽培にかかる現実の秒数の上限。動作確認を早く終えるために使う。省略時は上限なし |
| `PORT` | 待ち受けポート。省略時は8080 |
