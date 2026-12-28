# システム概要

## 全体構成

Phase 5の住宅までの構成。図のサービスはすべて実装済みである。

```mermaid
flowchart TB
    Browser["Web<br/>React + Phaser"]
    IdP["外部IdP"]
    Route["パスによる振り分け<br/>ローカル: Vite proxy<br/>本番: ロードバランサ"]

    Browser -->|ログイン| IdP
    Browser -->|"REST + JWT"| Route

    subgraph P1["Phase 1"]
        Player
        Land
        Farm
        Inventory
    end
    subgraph P2["Phase 2"]
        Market
        Wallet
    end
    subgraph P3["Phase 3"]
        Production
        Shop
    end
    subgraph P4["Phase 4"]
        Town
        Population
    end
    subgraph P5["Phase 5"]
        Building
    end

    Route --> P1
    Route --> P2
    Route --> P3
    Route --> P4
    Route --> P5

    Player --- PlayerDB[(player)]
    Land --- LandDB[(land)]
    Farm --- FarmDB[(farm)]
    Inventory --- InventoryDB[(inventory)]
    Market --- MarketDB[(market)]
    Production --- ProductionDB[(production)]
    Shop --- ShopDB[(shop)]
    Town --- TownDB[(town)]
    Population --- PopulationDB[(population)]
    Building --- BuildingDB[(building)]
    Wallet --- WalletDB[(wallet)]

    P1 <-->|イベント| PubSub{{"Pub/Sub"}}
    P2 <-->|イベント| PubSub
    P3 <-->|イベント| PubSub
    P4 <-->|イベント| PubSub
    P5 <-->|イベント| PubSub
```

BFFは設けず、画面が複数サービスの結果をまとめる。呼び出しが増えて問題になった時点で再検討する。

## サービスの内部構造

```mermaid
flowchart LR
    Presentation["presentation<br/>HTTP、認証"] --> Application["application<br/>ユースケース、トランザクション"]
    Infrastructure["infrastructure<br/>PostgreSQL、Pub/Sub"] --> Application
    Application --> Domain["domain<br/>集約、不変条件"]
    Infrastructure --> Domain
```

ドメイン層は標準ライブラリだけに依存する。業務ルールのないサービスや処理に、形だけの層を作らない。

## 通信の使い分け

| 用途 | 方式 |
|---|---|
| 画面からの操作と参照 | REST |
| 他サービスへの事実の通知、サービスをまたぐ処理 | Pub/Subのイベント |
| サービス間の同期呼び出し | 原則使わない。最新の値が必要で、相手の停止時に失敗してよい場合だけ使う |

イベントは少なくとも1回届く前提とし、送信側はOutbox、受信側は `eventId` による重複排除を使う。版付きで状態を受け取るだけのTownは、版の比較で重複を防ぐ（[ADR 0005](../adr/0005-outbox-and-saga.md)）。

## 主要なシーケンス

次の6つは、すべて実装済みである。

### 種まき（Phase 1）

種はInventory、畑はFarmが所有するため、結果は非同期に確定する。

```mermaid
sequenceDiagram
    actor P as プレイヤー
    participant F as Farm
    participant B as Pub/Sub
    participant I as Inventory

    P->>F: 種まき（Idempotency-Key）
    F->>F: 区画の権利と空きを確認
    F->>F: 栽培を「種の確保待ち」で保存 + Outbox
    F-->>P: 202 Accepted
    F->>B: farm.planting_requested
    B->>I: 配信
    alt 種がある
        I->>I: 種を出庫 + Outbox
        I->>B: inventory.seed_consumed
        B->>F: 配信
        F->>F: 「成長中」にして開始時刻を記録
    else 種がない
        I->>B: inventory.seed_rejected
        B->>F: 配信
        F->>F: 栽培を取り消し、畑を空ける
    end
```

### 収穫（Phase 1）

```mermaid
sequenceDiagram
    actor P as プレイヤー
    participant F as Farm
    participant B as Pub/Sub
    participant I as Inventory

    P->>F: 収穫
    F->>F: ゲーム内時間から成熟を判定
    F->>F: 「収穫済み」に変更 + Outbox（同一トランザクション）
    F-->>P: 200 OK
    F->>B: farm.crop_harvested
    B->>I: 配信（重複の可能性あり）
    I->>I: eventIdが未処理なら入庫
```

在庫への反映は少し遅れるため、画面では「まもなく在庫に入ります」と表示する。

### 土地の購入（Phase 2）

Landが進行役となる。先に区画を購入手続き中にして、ほかのプレイヤーが同時に買えないようにする。

```mermaid
sequenceDiagram
    actor P as 買い手
    participant L as Land
    participant W as Wallet

    P->>L: 区画の購入（Idempotency-Key）
    L->>L: 区画を購入手続き中にする
    L-->>P: 202 Accepted
    L->>W: 代金の確保を依頼
    alt 残高不足
        W-->>L: 確保失敗
        L->>L: 手続きを取り消し、区画を販売中に戻す（補償）
    else 確保成功
        W-->>L: 確保済み
        L->>L: 所有者を設定 + Outbox（land.parcel_owner_changed）
        L->>W: 確保した代金を運営の口座へ支払うよう依頼
        W-->>L: 支払い済み
        L->>L: 手続きを完了
    end
```

LandとWallet間の矢印はすべてPub/Sub経由である。所有者の設定が後戻りしない境目となる。30秒たっても結果が届かなければ、Landが同じIDで依頼を再送する。Walletの確保と支払いは、市場での購入と同じ操作を使う。

### 土地の売却（Phase 5）

プレイヤー間の売買では、代金を確保する前に、区画を使うサービスに区画を止めてもらう（[ADR 0017](../adr/0017-land-resale.md)）。農地ではFarm、商工業地ではProductionとShop、住宅地ではBuildingが答える。

```mermaid
sequenceDiagram
    actor P as 買い手
    participant L as Land
    participant U as Farm、ProductionとShop、またはBuilding
    participant W as Wallet

    P->>L: 売り出し中の区画を購入（見た価格を付ける）
    L-->>P: 202 Accepted
    L->>U: 区画を止めるよう依頼
    alt 栽培中、製造中、建築中、棚に商品がある
        U-->>L: 使用中
        L->>L: 手続きを取り消す
        L->>U: 止めた区画を戻すよう通知（補償）
    else 使用中でない
        U->>U: 種まき、製造、陳列、設置、建築を断る
        U-->>L: 止めた
        L->>W: 代金の確保を依頼
        alt 残高不足
            W-->>L: 確保失敗
            L->>L: 手続きを取り消す
            L->>U: 止めた区画を戻すよう通知（補償）
        else 確保成功
            W-->>L: 確保済み
            L->>L: 所有者を変更
            L->>U: 新しい所有者を通知（止めた区画も戻る）
            L->>W: 確保した代金を売り手へ支払うよう依頼
            W-->>L: 支払い済み
            L->>L: 手続きを完了
        end
    end
```

運営の買い取りでは代金の確保を省き、所有者をなくしてから、運営からの支払いをWalletに依頼する。各サービスは、所有者のいなくなった区画の設備と住宅を撤去する。

### 市場での購入（Phase 2）

Marketが進行役となるSaga。売り手の商品は、出品時にInventoryで引当済みとする。

```mermaid
sequenceDiagram
    actor P as 買い手
    participant M as Market
    participant W as Wallet
    participant I as Inventory

    P->>M: 購入（Idempotency-Key）
    M->>M: 出品の残数を確保し、注文を作成
    M-->>P: 202 Accepted
    M->>W: 代金の確保を依頼
    alt 残高不足
        W-->>M: 確保失敗
        M->>M: 残数を戻し、注文を取り消す
    else 確保成功
        W-->>M: 確保済み
        M->>I: 引当済み商品の移転を依頼
        alt 移転失敗
            I-->>M: 移転失敗
            M->>W: 確保の解除を依頼（補償）
            W-->>M: 解除済み
            M->>M: 残数を戻し、注文を取り消す
        else 移転成功
            I-->>M: 移転済み
            M->>W: 確保した代金の支払いを依頼
            W-->>M: 支払い済み
            M->>M: 注文を完了
        end
    end
```

Market、Wallet、Inventory間の矢印はすべてPub/Sub経由である。商品の移転が後戻りしない境目となる。代金は確保済みなので、その後の支払いは取り消さずに成功するまで再試行する。応答がない場合も失敗とみなさず、同じIDで再送して結果を確かめる。

取り下げた出品は、新しい注文を受けない。進行中の注文がすべて終わってから、Marketが引当の解除を依頼する。

### 製造（Phase 3）

加工場の設置は、[土地の購入](#土地の購入phase-2)と同じ流れで、Productionが代金の確保と支払いを依頼する。製造では、材料の出庫が後戻りしない境目となる。

```mermaid
sequenceDiagram
    actor P as プレイヤー
    participant D as Production
    participant I as Inventory

    P->>D: 製造の開始（Idempotency-Key）
    D-->>P: 202 Accepted
    D->>I: すべての材料の出庫を依頼
    alt 材料が1つでも足りない
        I-->>D: 出庫できない
        D->>D: 製造を取り消す（材料は減っていない）
    else 材料がそろっている
        I-->>D: 出庫済み
        D->>D: 完成するゲーム内時間を記録
        loop 1秒ごと
            D->>D: 期限を過ぎた製造を探し、入庫待ちにする
        end
        D->>I: 完成品の入庫を依頼
        I-->>D: 入庫済み
        D->>D: 製造を完了し、加工場を空ける
    end
```

ProductionとInventory間の矢印はすべてPub/Sub経由である。

### 住民の家賃と買い物（Phase 4〜5）

店舗の設置も、土地の購入と同じ流れで進む。棚の商品は並べたときに引き当て、売れた分だけを出庫する（[ADR 0012](../adr/0012-shop-sales.md)）。買い手と代金の流れは [ADR 0016](../adr/0016-residents-purchases.md)、家賃は [ADR 0021](../adr/0021-housing.md) に記録した。

```mermaid
sequenceDiagram
    participant R as Population
    participant H as Building
    participant S as Shop
    participant I as Inventory
    participant W as Wallet
    participant T as Town

    R->>T: 今日の人口
    T->>T: 道の景観の段階を決める
    R->>W: 1日分の、住民への発行を依頼
    W-->>R: 発行済み
    R->>H: 1日分の家賃を依頼（日付と人口）
    H->>H: 人が住む家を決める
    H->>W: 家ごとに、住民から所有者への家賃を依頼
    W-->>H: 確保済み、または残高不足
    H-->>R: 払えた合計
    loop ゲーム内の1時間ごと
        R->>S: 買い物を依頼（品目と数）
        S->>S: 安い棚から順に選ぶ
        S->>W: 棚ごとに、住民の代金の確保を依頼
        alt 住民の残高が足りない
            W-->>S: 確保できない
            S->>S: 商品を棚に戻す
        else 確保できた
            W-->>S: 確保済み
        end
        S-->>R: 買えた数
        S->>I: 確保できた分の、引当済み商品の出庫を依頼
        I-->>S: 出庫済み
        S->>W: 店主への支払いを依頼
        W-->>S: 支払い済み
    end
    R->>R: 満足度から、次の日の人口を決める
```

サービス間の矢印はすべてPub/Sub経由である。代金の確保が後戻りしない境目となる。

## 時間

作物の状態は定期更新せず、開始時刻と現在のゲーム内時間から計算する。このため、ログアウト中やサーバー停止中も成長が進む（[ADR 0003](../adr/0003-game-time.md)）。製造の完了や自動販売のように、誰も見ていなくても他サービスへ影響する処理は、担当サービスが期限を過ぎたものをDBから定期的に探して行う（[ADR 0009](../adr/0009-production-and-shop.md)）。製造の完了はProductionが、住宅の完成はBuildingが、住民の家賃と買い物の依頼と、人口の1日ごとの更新はPopulationが行う。

## 技術選定

| 技術 | 理由 |
|---|---|
| Go | 起動が速く、実行ファイルが小さいためCloud Runに向く。HTTPルーティング、ログ、テストは標準ライブラリで足りる |
| PostgreSQL + pgx | トランザクション、CHECK制約、行ロックで残高と在庫を守れる |
| Pub/Sub | 運用が軽く、Emulatorによりローカルで開発できる。重複配信があるため冪等性の学習にもなる |
| React + Vite | フォームや一覧などのUIを担当する |
| Phaser | マップの描画と入力を担当する。容量が大きいため、街の画面を開くときに読み込む |
| Vitest | Viteの設定をそのまま使える |
| go-oidc | JWTの検証と公開鍵の更新を自作しない |
| goose | SQLのマイグレーションを実行ファイルに含め、起動時に適用する |

ORM、HTTPフレームワーク、DIコンテナは使わない。
