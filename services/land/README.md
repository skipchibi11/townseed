# Landサービス

区画と所有権を担当します。`player.registered` を受けて初期区画を付与し、`land.parcel_owner_changed` を発行します。運営が持つ区画の購入も、用途（農地か商工業地）を選んで受け付け、代金の確保と支払いを [Walletに依頼](../../docs/adr/0007-wallet-commands.md) します。

購入した区画は、価格を付けてほかのプレイヤーに売るか、運営に買い取ってもらえます。Farm、Production、Shopに区画を止めてもらってから代金と所有者を動かし、使用中なら取り消します（[ADR 0017](../../docs/adr/0017-land-resale.md)）。30秒たっても結果が届かない依頼は、同じIDで再送します。

1秒ごとに残りの区画を数え、登録用か販売用が20を切ると、街を下側へ8行広げて `land.town_expanded` を発行します。4回まで広がります（[ADR 0018](../../docs/adr/0018-town-expansion.md)）。1人が購入して持てる区画は10までです。

- API: [contracts/openapi/land.yaml](../../contracts/openapi/land.yaml)
- イベント: [contracts/events](../../contracts/events/README.md)
- 所有データ: [データ所有権](../../docs/architecture/data-ownership.md)

マイグレーションは起動時に適用します。テストはリポジトリ直下で `make test-land` と `make integration-land` を実行します。

| 環境変数 | 内容 |
|---|---|
| `DATABASE_URL` | 専用データベースの接続文字列 |
| `PUBSUB_PROJECT` | Pub/Subのプロジェクト。ローカルでは `PUBSUB_EMULATOR_HOST` も指定する |
| `AUTH_ISSUER`、`AUTH_AUDIENCE`、`AUTH_JWKS_URL` | JWTの発行者、対象者、公開鍵の取得先 |
| `PORT` | 待ち受けポート。省略時は8080 |
