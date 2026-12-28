# Walletサービス

口座、残高、代金の確保、台帳を担当します。登録の通知を受けて初期資金を発行し、ほかのサービスの依頼で代金を確保し、支払いか解除を行います。店舗の売り上げのように、運営の口座から通貨を発行する支払いも受けます（[ADR 0012](../../docs/adr/0012-shop-sales.md)）。住民の口座には、残高の上限を超えない分だけを発行します（[ADR 0015](../../docs/adr/0015-residents-account.md)）。

店舗の売り上げには、支払いと同時に、依頼された額の売上税を回収します（[ADR 0019](../../docs/adr/0019-sales-tax.md)）。

依頼（`wallet.*_requested`）は `wallet-commands` トピックで受け、結果を `wallet-events` へ発行します。通貨の設計は [ADR 0006](../../docs/adr/0006-currency-and-ledger.md)、依頼の設計は [ADR 0007](../../docs/adr/0007-wallet-commands.md) にあります。

- API: [contracts/openapi/wallet.yaml](../../contracts/openapi/wallet.yaml)
- イベント: [contracts/events](../../contracts/events/README.md)
- 所有データ: [データ所有権](../../docs/architecture/data-ownership.md)

マイグレーションは起動時に適用します。テストはリポジトリ直下で `make test-wallet` と `make integration-wallet` を実行します。

| 環境変数 | 内容 |
|---|---|
| `DATABASE_URL` | 専用データベースの接続文字列 |
| `PUBSUB_PROJECT` | Pub/Subのプロジェクト。ローカルでは `PUBSUB_EMULATOR_HOST` も指定する |
| `AUTH_ISSUER`、`AUTH_AUDIENCE`、`AUTH_JWKS_URL` | JWTの発行者、対象者、公開鍵の取得先 |
| `STARTER_FUNDS` | 登録時に発行する初期資金。省略時は1000 |
| `PORT` | 待ち受けポート。省略時は8080 |
