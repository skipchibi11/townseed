# Playerサービス

プレイヤーの登録とプロフィールを担当します。登録すると `player.registered` を発行し、LandとInventoryが初期の区画と種を付与します。登録の定員は、Landの `land.town_expanded` を受けて、初期付与用の区画と同じ数まで増やします（[ADR 0018](../../docs/adr/0018-town-expansion.md)）。

- API: [contracts/openapi/player.yaml](../../contracts/openapi/player.yaml)
- イベント: [contracts/events](../../contracts/events/README.md)
- 所有データ: [データ所有権](../../docs/architecture/data-ownership.md)

マイグレーションは起動時に適用します。テストはリポジトリ直下で `make test-player` と `make integration-player` を実行します。

| 環境変数 | 内容 |
|---|---|
| `DATABASE_URL` | 専用データベースの接続文字列 |
| `PUBSUB_PROJECT` | Pub/Subのプロジェクト。ローカルでは `PUBSUB_EMULATOR_HOST` も指定する |
| `AUTH_ISSUER`、`AUTH_AUDIENCE`、`AUTH_JWKS_URL` | JWTの発行者、対象者、公開鍵の取得先 |
| `PORT` | 待ち受けポート。省略時は8080 |
