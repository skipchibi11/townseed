# ドメインモデル

Phase 1〜2の範囲を対象とする。Player、Parcel、Field、Stockは実装済み。`use`（用途）、引当、Market、Walletは、必要になるPhase 2以降で実装する。

## 集約

```mermaid
classDiagram
    namespace PlayerContext {
        class Player {
            PlayerId id
            string displayName
        }
    }
    namespace LandContext {
        class Parcel {
            ParcelId id
            Coordinate coordinate
            Terrain terrain
            LandUse use
            PlayerId owner
            grantTo(player)
        }
    }
    namespace FarmContext {
        class Field {
            FieldId id
            ParcelId parcelId
            PlayerId cultivator
            requestPlanting(crop)
            harvest(now)
        }
        class Planting {
            PlantingId id
            CropId crop
            PlantingStatus status
            GameTime startedAt
            GameTime maturesAt
            confirmSeed(now)
            rejectSeed()
        }
    }
    namespace InventoryContext {
        class Stock {
            PlayerId owner
            ItemId item
            int64 onHand
            int64 reserved
            receive(quantity)
            issue(quantity)
            reserve(quantity)
        }
        class Reservation {
            ReservationId id
            int64 quantity
        }
    }
    namespace MarketContext {
        class Listing {
            ListingId id
            PlayerId seller
            ItemId item
            Money unitPrice
            int64 remaining
        }
        class Order {
            OrderId id
            PlayerId buyer
            int64 quantity
            Money total
            OrderStatus status
        }
    }
    namespace WalletContext {
        class Account {
            AccountId id
            Money balance
            Money held
        }
        class LedgerEntry {
            EntryId id
            AccountId debit
            AccountId credit
            Money amount
        }
    }

    Field "1" *-- "0..1" Planting : 現在の栽培
    Stock "1" *-- "*" Reservation
    Order ..> Listing : ListingId
    LedgerEntry ..> Account : AccountId
```

コンテキスト間の参照はIDだけで行う。同じ `PlayerId` でも、型は各サービスが自分で定義する。

## 不変条件

| 集約 | 不変条件 |
|---|---|
| Player | 1つのIdP利用者IDにつき1人。登録者数は街の定員を超えない |
| Parcel | 1つの座標に区画は1つ。所有者は最大1人。初期付与は1プレイヤーにつき1回 |
| Field | 1区画に1つ。同時に進む栽培は1つ。種まきと収穫ができるのは耕作者だけ。成熟前は収穫できず、同じ栽培を2回収穫できない |
| Stock | `0 ≤ reserved ≤ onHand`。出庫と引当は利用可能数の範囲内 |
| Listing | `remaining ≥ 0`。販売価格は1以上 |
| Order | 状態は決まった順にだけ進む。自分の出品は購入できない |
| Account | `0 ≤ held ≤ balance`。運営の発行用口座だけを例外とし、発行総量を追跡する |
| LedgerEntry | 金額は1以上。作成後に変更しない。貸方と借方の合計は常に一致する |

同時更新では、集約の版による楽観的ロックか行ロックを使い、数量と残高にはCHECK制約も付ける。

## 栽培の状態

```mermaid
stateDiagram-v2
    [*] --> AwaitingSeed: 種まきの要求
    AwaitingSeed --> Growing: 種を消費できた
    AwaitingSeed --> Rejected: 種がない
    Growing --> Harvested: 成熟後に収穫
    Rejected --> [*]
    Harvested --> [*]
```

「成熟」は保存する状態ではなく、`Growing` かつ `maturesAt ≤ 現在のゲーム内時間` から判定する。

## 注文の状態

```mermaid
stateDiagram-v2
    [*] --> Pending: 注文を受け付け、残数を確保
    Pending --> FundsHeld: 代金を確保
    Pending --> Cancelled: 残高不足
    FundsHeld --> GoodsTransferred: 商品を移転
    FundsHeld --> Compensating: 移転失敗
    Compensating --> Cancelled: 代金の確保を解除
    GoodsTransferred --> Completed: 代金を支払い
    Completed --> [*]
    Cancelled --> [*]
```

## ドメインイベント（Phase 1）

| イベント | 発行元 | 受信側の処理 |
|---|---|---|
| `player.registered` | Player | Landが初期区画を、Inventoryが種を付与する |
| `land.parcel_owner_changed` | Land | Farmが耕作者を更新する |
| `farm.planting_requested` | Farm | Inventoryが種を出庫する |
| `inventory.seed_consumed` | Inventory | Farmが成長を開始する |
| `inventory.seed_rejected` | Inventory | Farmが栽培を取り消す |
| `farm.crop_harvested` | Farm | Inventoryが収穫物を入庫する |
