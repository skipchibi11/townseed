# Landサービス

区画と所有権を担当します。`player.registered` を受けて初期区画を付与し、`land.parcel_owner_changed` を発行します。運営が持つ区画の購入も、用途（農地、商工業地、住宅地）を選んで受け付け、代金の確保と支払いを [Walletに依頼](../../docs/adr/0007-wallet-commands.md) します。

購入した区画は、価格を付けてほかのプレイヤーに売るか、運営に買い取ってもらえます。Farm、Production、Shop、Buildingに区画を止めてもらってから代金と所有者を動かし、使用中なら取り消します（[ADR 0017](../../docs/adr/0017-land-resale.md)）。30秒たっても結果が届かない依頼は、同じIDで再送します。

1秒ごとに残りの区画を数え、登録用か販売用が20を切ると、街を下側へ8行広げて `land.town_expanded` を発行します。4回まで広がります（[ADR 0018](../../docs/adr/0018-town-expansion.md)）。1人が購入して持てる区画は10までです。

ゲーム内の日付が変わると、周りの加工場と店舗、住宅、川、街の景観からすべての区画の参考地価を計算し、`land.reference_prices_updated` を発行します。設備、住宅、景観は、Production、Shop、Building、Townの通知から複製を持ちます（[ADR 0020](../../docs/adr/0020-reference-price.md)、[ADR 0021](../../docs/adr/0021-housing.md)）。

- API: [contracts/openapi/land.yaml](../../contracts/openapi/land.yaml)
- イベント: [contracts/events](../../contracts/events/README.md)
- 所有データ: [データ所有権](../../docs/architecture/data-ownership.md)

マイグレーションは起動時に適用します。テストはリポジトリ直下で `make test-land` と `make integration-land` を実行します。

| 環境変数 | 内容 |
|---|---|
| `DATABASE_URL` | 専用データベースの接続文字列 |
| `PUBSUB_PROJECT` | Pub/Subのプロジェクト。ローカルでは `PUBSUB_EMULATOR_HOST` も指定する |
| `AUTH_ISSUER`、`AUTH_AUDIENCE`、`AUTH_JWKS_URL` | JWTの発行者、対象者、公開鍵の取得先 |
| `GAME_EPOCH` | ゲーム内の起点に対応する現実時刻（RFC 3339） |
| `GAME_TIME_RATE` | 現実の1秒で進むゲーム内の秒数。24で現実の1時間がゲーム内の1日 |
| `PORT` | 待ち受けポート。省略時は8080 |
