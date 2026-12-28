# Townサービス

全員の地図に見せる街の様子（畑、加工場、店舗、住宅）を集め、人口から道の景観の段階を決めます。担当サービスの表は参照せず、様子の通知を受け取って複製を持ちます（[ADR 0014](../../docs/adr/0014-town-scenery.md)）。

所有者、在庫、売り上げ、入居の状況は受け取らず、返しません。区画の用途と所有の状態は、LandのAPIから得ます。

通知には版があり、保存済みの版より新しい通知だけを使います。同じ通知が重複しても、順序が入れ替わっても、結果は変わりません。撤去された設備と住宅は、版だけを残して地図から外します。

新しい人口を保存すると、景観の段階を `town.landscape_updated` で知らせます。Landが参考地価の計算に使います（[ADR 0020](../../docs/adr/0020-reference-price.md)）。

- API: [contracts/openapi/town.yaml](../../contracts/openapi/town.yaml)
- イベント: [contracts/events](../../contracts/events/README.md)
- 所有データ: [データ所有権](../../docs/architecture/data-ownership.md)

マイグレーションは起動時に適用します。テストはリポジトリ直下で `make test-town` と `make integration-town` を実行します。

| 環境変数 | 内容 |
|---|---|
| `DATABASE_URL` | 専用データベースの接続文字列 |
| `PUBSUB_PROJECT` | Pub/Subのプロジェクト。ローカルでは `PUBSUB_EMULATOR_HOST` も指定する |
| `AUTH_ISSUER`、`AUTH_AUDIENCE`、`AUTH_JWKS_URL` | JWTの発行者、対象者、公開鍵の取得先 |
| `PORT` | 待ち受けポート。省略時は8080 |
