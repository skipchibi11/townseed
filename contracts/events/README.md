# イベント契約

サービス間で配信するイベントの規約です。イベントごとのJSON Schemaは `<発行元>/<イベント名>.v<版>.schema.json` にあります。各サービスの単体テストは、`data` の形がスキーマの例と一致することを確認します。

## 共通エンベロープ

```json
{
  "eventId": "0199f6c2-5d0a-7c3e-9a41-0b6f0c1d2e3f",
  "eventType": "farm.crop_harvested.v1",
  "occurredAt": "2026-12-26T13:00:00Z",
  "aggregateId": "0199f6c2-0000-7000-8000-000000000001",
  "correlationId": "0199f6c2-1111-7000-8000-000000000002",
  "data": {}
}
```

| 項目 | 意味 |
|---|---|
| `eventId` | イベントの一意なID（UUID）。再配信されても変わらず、受信側の重複排除に使う |
| `eventType` | `<発行元>.<過去形の出来事>.v<版>` |
| `occurredAt` | 発生した現実時刻（UTC、RFC 3339） |
| `aggregateId` | 変更された集約のID。Pub/Subのordering keyにも使う |
| `correlationId` | 一連の処理を追跡するID。発端となったリクエストの値を引き継ぐ |
| `data` | イベント固有の内容 |

## 依頼

複数のサービスが同じ操作を頼む場合は、受信側が依頼の形を決める（[ADR 0007](../../docs/adr/0007-wallet-commands.md)、[ADR 0008](../../docs/adr/0008-inventory-reservations.md)、[ADR 0010](../../docs/adr/0010-inventory-issue-and-receipt.md)、[ADR 0012](../../docs/adr/0012-shop-sales.md)、[ADR 0015](../../docs/adr/0015-residents-account.md)、[ADR 0016](../../docs/adr/0016-residents-purchases.md)、[ADR 0021](../../docs/adr/0021-housing.md)）。Wallet、Inventory、Shop、Buildingが使う。

| 依頼 | 結果 |
|---|---|
| `wallet.hold_requested` | `wallet.hold_placed` または `wallet.hold_rejected` |
| `wallet.settlement_requested` | `wallet.hold_settled` |
| `wallet.release_requested` | `wallet.hold_released` |
| `wallet.payout_requested` | `wallet.payout_completed` |
| `wallet.allowance_requested` | `wallet.allowance_completed` |
| `inventory.reservation_requested` | `inventory.reservation_placed` または `inventory.reservation_rejected` |
| `inventory.transfer_requested` | `inventory.transfer_completed` または `inventory.transfer_rejected` |
| `inventory.release_requested` | `inventory.reservation_released` |
| `inventory.issue_requested` | `inventory.issue_completed` または `inventory.issue_rejected` |
| `inventory.reserved_issue_requested` | `inventory.reserved_issue_completed` |
| `inventory.receipt_requested` | `inventory.receipt_completed` |
| `shop.purchase_requested` | `shop.purchase_completed` |
| `building.rent_requested` | `building.rent_completed` |

- 依頼は `<受信側>-commands` トピックへ送り、結果は `<受信側>-events` トピックで受け取る。
- `aggregateId` とordering keyには、Walletでは `holdId`（運営からの支払いは `payoutId`、住民への発行は `allowanceId`）、Inventoryでは引当に関する依頼に `reservationId`、出庫に `issueId`、入庫に `receiptId`、Shopでは `purchaseId`、Buildingでは `rentId` を使う。
- `wallet.hold_requested` に `tax` を付けると、支払いと同時に、受け取ったプレイヤーから運営が売上税を回収する（[ADR 0019](../../docs/adr/0019-sales-tax.md)）。
- 結果が届かないときは、同じIDと同じ内容で依頼を再送する。通貨や在庫は二重に動かず、同じ結果がもう一度届く。

## 区画の売買の確認

`land.transfer_requested` には、Farm、Production、Shop、Buildingがそれぞれ `<発行元>.transfer_checked` で答える（[ADR 0017](../../docs/adr/0017-land-resale.md)）。同じ問い合わせに複数のサービスが答えるため、依頼ではなくLandの通知として `land-events` に流す。`transfer_requested`、`transfer_cancelled`、`parcel_owner_changed` は区画の版を共有し、受信側は保存済みの版より古い通知を使わない。答えが届かなければ、Landが同じ版で再送する。

## 様子の通知

`land.parcel_owner_changed`、`farm.field_updated`、`production.workshop_updated`、`shop.shop_updated`、`building.house_updated`、`population.population_updated`、`town.landscape_updated` は、変わった後の状態と版を知らせる。受信側は、保存済みの版より新しい通知だけを使う。順序が入れ替わったり途中の通知が失われたりしても、最後の通知で正しい状態になる。

`land.town_expanded` は、減ることのない合計だけを知らせるため、版を付けない。受信側は、より大きい値だけを使う（[ADR 0018](../../docs/adr/0018-town-expansion.md)）。

`land.reference_prices_updated` は、版の代わりにゲーム内の日付を使う。受信側は、区画ごとに、保存済みの日付より古い通知を使わない（[ADR 0020](../../docs/adr/0020-reference-price.md)）。

## 規則

- 発行元のサービスだけがスキーマを変更できる。依頼のスキーマは受信側が変更する。
- 任意項目の追加は同じ版で行う。項目の削除、改名、意味の変更は新しい版にし、受信側の移行が終わるまで両方を発行する。
- 受信側は未知の項目を無視する。
- 金額と数量は整数で表す。
- 個人情報や認証情報を含めない。
