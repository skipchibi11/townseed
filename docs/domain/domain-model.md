# ドメインモデル

Phase 5の住宅までに実装した分を対象とする。Player、Parcel、Field、Stock、Account、Hold、LedgerEntry、ParcelPurchase、Reservation、Transfer、Issue、Receipt、Listing、Order、Workshop、Run、Shop、Display、Sale、Payout、Allowance、Census、House、Rentは実装済み。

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
            Money askingPrice
            grantTo(player)
            offer(player, price)
        }
        class Town {
            int expansions
            expandIfNeeded(startersLeft, forSaleLeft)
        }
        class ParcelPurchase {
            PurchaseId id
            ParcelId parcelId
            PlayerId buyer
            PlayerId seller
            LandUse use
            Money price
            PurchaseStatus status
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
            PlayerId owner
            ItemId item
            int64 quantity
            int64 remaining
            ReservationStatus status
        }
        class Transfer {
            TransferId id
            PlayerId recipient
            int64 quantity
        }
        class ReservedIssue {
            IssueId id
            ReservationId reservation
            int64 quantity
        }
        class Issue {
            IssueId id
            PlayerId owner
            IssueLine[] lines
        }
        class Receipt {
            ReceiptId id
            PlayerId owner
            ItemId item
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
            ListingStatus status
        }
        class Order {
            OrderId id
            PlayerId buyer
            int64 quantity
            Money total
            OrderStatus status
        }
    }
    namespace ProductionContext {
        class Workshop {
            WorkshopId id
            ParcelId parcelId
            PlayerId owner
            Money price
            WorkshopStatus status
            startRun(recipe, batches)
        }
        class Run {
            RunId id
            ItemId recipe
            int64 batches
            int64 output
            RunStatus status
            GameTime startedAt
            GameTime completesAt
            finish(now)
        }
    }
    namespace ShopContext {
        class Shop {
            ShopId id
            ParcelId parcelId
            PlayerId owner
            Money price
            ShopStatus status
            place(shelf, item, unitPrice, quantity)
        }
        class Display {
            DisplayId id
            int64 shelf
            ItemId item
            Money unitPrice
            int64 quantity
            int64 remaining
            DisplayStatus status
            sell(purchase, wanted)
            restock(quantity)
            withdraw(player)
        }
        class Sale {
            SaleId id
            PurchaseId purchase
            int64 quantity
            Money total
            int64 date
            SaleStatus status
        }
    }
    namespace BuildingContext {
        class House {
            HouseId id
            ParcelId parcelId
            Money price
            bool paid
            HouseStatus status
            GameTime startedAt
            GameTime completesAt
            complete(now)
        }
        class Rent {
            RentId id
            int64 date
            int64 population
            Money paid
            occupied()
        }
        class Payment {
            PaymentId id
            HouseId house
            PlayerId payee
            Money amount
            PaymentStatus status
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
            AccountId from
            AccountId to
            Money amount
        }
        class Hold {
            HoldId id
            Owner payer
            Owner payee
            Money amount
            HoldStatus status
        }
        class Allowance {
            AllowanceId id
            Money amount
            Money limit
        }
        class Payout {
            PayoutId id
            PlayerId payee
            Money amount
            string purpose
        }
    }

    Field "1" *-- "0..1" Planting : 現在の栽培
    Stock "1" <.. "*" Reservation : 所有者と品目
    Transfer ..> Reservation : ReservationId
    ReservedIssue ..> Reservation : ReservationId
    ParcelPurchase ..> Parcel : ParcelId
    Order ..> Listing : ListingId
    Run ..> Workshop : WorkshopId
    Workshop ..> Parcel : ParcelId
    Shop ..> Parcel : ParcelId
    Display ..> Shop : ShopId
    Sale ..> Display : DisplayId
    House ..> Parcel : ParcelId
    Rent "1" *-- "*" Payment : 入居中の家ごと
    Payment ..> House : HouseId
    LedgerEntry ..> Account : AccountId
```

コンテキスト間の参照はIDだけで行う。同じ `PlayerId` でも、型は各サービスが自分で定義する。

## 不変条件

| 集約 | 不変条件 |
|---|---|
| Player | 1つのIdP利用者IDにつき1人。登録者数は街の定員を超えない。定員は、初期付与用の区画が増えた後にだけ増える |
| Parcel | 1つの座標に区画は1つ。所有者は最大1人。初期付与は1プレイヤーにつき1回。用途は所有者が決まるときに付き、所有者がいる間は変わらない。初期区画は売れない |
| ParcelPurchase | 購入できるのは、所有者のいない販売用の平地か、所有者が売り出した区画だけ。1つの区画で、所有者が変わる前の購入は1つ。1人が購入して持てるのは、手続き中を含めて10区画まで |
| Field | 1区画に1つ。農地にだけ作れる。同時に進む栽培は1つ。種まきと収穫ができるのは耕作者だけ。成熟前は収穫できず、同じ栽培を2回収穫できない |
| Stock | `0 ≤ reserved ≤ onHand`。出庫と引当は利用可能数の範囲内 |
| Reservation | `0 ≤ remaining ≤ quantity`。移転と出庫ができるのは残りの範囲内。解除すると残りは0になる |
| Transfer | 所有者自身には移せない。同じIDの移転は1回だけ |
| Issue | すべての品目がそろうときだけ、まとめて減らす。同じIDの出庫は1回だけ |
| ReservedIssue | 引当の残りの範囲内。同じIDの出庫は1回だけ |
| Receipt | 数量は1以上。同じIDの入庫は1回だけ |
| Listing | `remaining ≥ 0`。販売価格は1以上 |
| Order | 状態は決まった順にだけ進む。自分の出品は購入できない |
| Workshop | 1区画に1つ。商工業地に、その所有者だけが設置できる。代金を確保するまで使えない |
| Run | 1つの加工場で同時に進む製造は1つ。1〜10回分。状態は決まった順にだけ進み、期限より前に完成しない |
| Shop | 1区画に1つ。商工業地に、その所有者だけが設置できる。代金を確保するまで使えない |
| Display | `0 ≤ remaining ≤ quantity`。加工品だけで、販売価格は1以上かつ基準価格以下。1つの棚に進行中の陳列は1つ |
| Sale | 1つの陳列で、同じ買い物に1件だけ。住民の代金を確保してから出庫し、出庫してから支払いを受ける。確保できなければ取り消し、商品を棚に戻す |
| House | 1区画に1軒。住宅地に、その所有者だけが建てられる。代金を確保してから期限までは完成しない。建築費の支払いが済むまで、区画は売れない |
| Rent | 1日に1件。その日の始まりまでに完成した住宅のうち、人口÷15軒（端数は切り捨て）までに払う。1軒につき1日に1回だけ |
| Account | `0 ≤ held ≤ balance`。運営の口座だけは負の残高を認める。全口座の残高の合計は0 |
| Hold | 支払えるのはプレイヤーと住民、受け取れるのはプレイヤーと運営だけ。支払先と金額は後から変えない。支払いと解除は、確保中のものにどちらか1回だけ |
| Payout | 金額は1以上。同じIDの支払いは1回だけ |
| Allowance | 発行後の住民の残高は、発行の前から超えていない限り上限を超えない。同じIDの発行は1回だけ |
| Census | 1日に1件。人口は20人を下回らず、増えるときに上限を超えない。買えた数は、欲しがった数を超えない。結果を待つ買い物は1件だけで、家賃の結果が届くまで買い物を始めない。1日分がそろうまで次の日へ進まない |
| LedgerEntry | 金額は1以上。作成後に変更しない。移動元と移動先は異なる口座 |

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

## 区画の購入の状態

```mermaid
stateDiagram-v2
    [*] --> Pending: 運営からの購入を受け付け、区画を販売中から外す
    [*] --> Preparing: プレイヤー間の売買か、運営の買い取りを受け付ける
    Preparing --> Pending: 使う側のサービスがすべて区画を止めた
    Preparing --> Paying: 運営の買い取りで、区画が止まり、所有者をなくした
    Preparing --> Cancelled: 使用中
    Pending --> Paying: 代金を確保し、所有者を変更
    Pending --> Cancelled: 残高不足、または口座がない
    Paying --> Completed: 代金を支払い
    Completed --> [*]
    Cancelled --> [*]: 区画を元の状態に戻す。売り出しは残る
```

## 出品の状態

```mermaid
stateDiagram-v2
    [*] --> Reserving: 出品を受け付け
    Reserving --> Open: 在庫を引当
    Reserving --> Rejected: 在庫不足
    Open --> SoldOut: 残りが0で、進行中の注文もない
    Open --> Withdrawing: 取り下げ
    Withdrawing --> Withdrawn: 進行中の注文が終わり、引当を解除
    SoldOut --> [*]
    Withdrawn --> [*]
    Rejected --> [*]
```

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

## 加工場の設置の状態

```mermaid
stateDiagram-v2
    [*] --> Pending: 設置を受け付け
    Pending --> Paying: 代金を確保。この時点から使える
    Pending --> Cancelled: 残高不足、または口座がない
    Paying --> Ready: 代金を支払い
    Cancelled --> [*]: 同じ区画でやり直せる
```

## 製造の状態

```mermaid
stateDiagram-v2
    [*] --> AwaitingMaterials: 製造を受け付け
    AwaitingMaterials --> InProgress: すべての材料を出庫
    AwaitingMaterials --> Rejected: 材料が足りない
    InProgress --> Storing: 期限を過ぎて完成
    Storing --> Completed: 完成品を入庫
    Completed --> [*]
    Rejected --> [*]
```

## 陳列の状態

店舗の設置は、[加工場の設置](#加工場の設置の状態)と同じように進む。

```mermaid
stateDiagram-v2
    [*] --> Reserving: 陳列を受け付け
    Reserving --> Open: 在庫を引当
    Reserving --> Rejected: 在庫不足
    Open --> SoldOut: 残りが0で、出庫待ちの販売もない
    Open --> Withdrawing: 取り下げ
    Withdrawing --> Withdrawn: 途中の販売が終わり、引当を解除
    SoldOut --> [*]
    Withdrawn --> [*]
    Rejected --> [*]
```

## 販売の状態

```mermaid
stateDiagram-v2
    [*] --> Holding: 住民が買う
    Holding --> Issuing: 住民の代金を確保
    Holding --> Cancelled: 残高不足。商品を棚に戻す
    Issuing --> Paying: 引当から商品を出庫
    Paying --> Completed: 代金を受け取る
    Completed --> [*]
    Cancelled --> [*]
```

## 住宅の状態

```mermaid
stateDiagram-v2
    [*] --> Pending: 建築を受け付け
    Pending --> Building: 建築費を確保
    Pending --> Cancelled: 残高不足、または口座がない
    Building --> Completed: 期限を過ぎて完成
    Completed --> Removed: 運営が区画を買い取った
    Cancelled --> [*]: 同じ区画でやり直せる
    Removed --> [*]
```

建築費の支払いは建築と並行して進み、完成を待たせない。家賃の支払いは、[販売](#販売の状態)から出庫を除いた流れで進む。

## ドメインイベント（Phase 1）

| イベント | 発行元 | 受信側の処理 |
|---|---|---|
| `player.registered` | Player | Landが初期区画を、Inventoryが種を付与する |
| `land.town_expanded` | Land | Playerが登録の定員を引き上げる |
| `land.parcel_owner_changed` | Land | Farmが耕作者と農地かどうかを、ProductionとShopが所有者と商工業地かどうかを、Buildingが所有者と住宅地かどうかを、Populationが所有者のいる区画の数を更新する |
| `farm.planting_requested` | Farm | Inventoryが種を出庫する |
| `inventory.seed_consumed` | Inventory | Farmが成長を開始する |
| `inventory.seed_rejected` | Inventory | Farmが栽培を取り消す |
| `farm.crop_harvested` | Farm | Inventoryが収穫物を入庫する |

## ドメインイベント（Phase 2、実装済みの分）

`player.registered` を受けて、Walletが口座を作り、初期資金を発行する。次の結果は、依頼したサービスが受け取る。Landは区画の購入に使い、所有者を設定すると `land.parcel_owner_changed` を発行する。

| イベント | 発行元 | 意味 |
|---|---|---|
| `wallet.hold_placed` | Wallet | 代金を確保した |
| `wallet.hold_rejected` | Wallet | 残高不足か、口座がなく確保できなかった |
| `wallet.hold_settled` | Wallet | 確保した代金を支払先へ移した |
| `wallet.hold_released` | Wallet | 確保をやめた |
| `inventory.reservation_placed` | Inventory | 在庫を引き当てた |
| `inventory.reservation_rejected` | Inventory | 在庫が足りないか、知らない品目で引き当てられなかった |
| `inventory.reservation_released` | Inventory | 引当の残りを解除した |
| `inventory.transfer_completed` | Inventory | 引当済みの在庫を移した |
| `inventory.transfer_rejected` | Inventory | 引当の残りが足りないか、解除済みで移せなかった |

## ドメインイベント（Phase 3、実装済みの分）

| イベント | 発行元 | 意味 |
|---|---|---|
| `inventory.issue_completed` | Inventory | 依頼されたすべての品目を出庫した |
| `inventory.issue_rejected` | Inventory | 在庫が足りないか、知らない品目があり、どれも出庫しなかった |
| `inventory.receipt_completed` | Inventory | 在庫に入庫した |
| `inventory.reserved_issue_completed` | Inventory | 引当済みの在庫を出庫した |
| `wallet.payout_completed` | Wallet | 運営の口座からプレイヤーへ支払った |

## ドメインイベント（Phase 4、実装済みの分）

| イベント | 発行元 | 受信側の処理 |
|---|---|---|
| `farm.field_updated` | Farm | 畑の作成、成長の開始、収穫のたびに、Townが畑の様子を更新する |
| `production.workshop_updated` | Production | 加工場が使えるようになった時と、製造の開始、完了のたびに、Townが加工場の様子を更新する |
| `wallet.allowance_completed` | Wallet | 住民の口座へ発行した。Populationが、その日の発行額を記録する |
| `shop.purchase_completed` | Shop | 住民の買い物で買える数が決まった。Populationが、その日の記録に加える |
| `shop.shop_updated` | Shop | 店舗が使えるようになった時と、陳列の開始、終了、販売のたびに、Townが店舗の様子を更新する |
| `population.population_updated` | Population | ゲーム内の1日が始まるたびに、Townが人口を更新し、道の景観の段階を決める |

## ドメインイベント（Phase 5の住宅、実装済みの分）

| イベント | 発行元 | 受信側の処理 |
|---|---|---|
| `building.house_updated` | Building | 建築の開始、完成、撤去のたびに、Townが住宅の様子を、Populationが人口の上限を、Landが参考地価に数える住宅を更新する |
| `building.rent_requested` | Population | Buildingが、その日に人が住む家を決め、家賃の確保をWalletに依頼する |
| `building.rent_completed` | Building | その日の家賃で払える合計が決まった。Populationが、その日の買い物を始める |
