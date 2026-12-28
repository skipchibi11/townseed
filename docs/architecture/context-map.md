# コンテキストマップ

矢印は情報の流れ（上流から下流）を表す。「将来像」の関係は見通しであり、着手時に見直す。

## 現在（Phase 5の住宅まで）

```mermaid
flowchart LR
    IdP["外部IdP"] -->|"JWT（各サービスで検証）"| Player
    Player -->|player.registered| Land
    Land -->|land.town_expanded| Player
    Player -->|player.registered| Inventory
    Player -->|player.registered| Wallet
    Land -->|land.parcel_owner_changed| Farm
    Farm <-->|"種の消費、収穫物の入庫"| Inventory
    Market <-->|"引当、移転"| Inventory
    Market <-->|"代金の確保、支払い"| Wallet
    Land <-->|"土地代の支払い、買い取り"| Wallet
    Land <-->|"売買中の区画の停止"| Farm
    Land <-->|"売買中の区画の停止"| Production
    Land <-->|"売買中の区画の停止"| Shop
    Land -->|land.parcel_owner_changed| Production
    Production <-->|"設置代の支払い"| Wallet
    Production <-->|"材料の出庫、完成品の入庫"| Inventory
    Land -->|land.parcel_owner_changed| Shop
    Shop <-->|"設置代の支払い、売り上げと売上税"| Wallet
    Shop <-->|"加工品の引当、出庫"| Inventory
    Farm -->|"畑の様子"| Town
    Production -->|"加工場の様子"| Town
    Shop -->|"店舗の様子"| Town
    Land -->|land.parcel_owner_changed| Population
    Population <-->|"住民への発行"| Wallet
    Population <-->|"住民の買い物"| Shop
    Population -->|"人口"| Town
    Production -->|"加工場の様子"| Land
    Shop -->|"店舗の様子"| Land
    Town -->|"景観の段階"| Land
    Land -->|"参考地価"| Shop
    Land -->|"所有者、参考地価"| Building
    Land <-->|"売買中の区画の停止"| Building
    Building <-->|"建築費と家賃の支払い"| Wallet
    Population <-->|"1日分の家賃"| Building
    Building -->|"住宅の様子"| Town
    Building -->|"住宅の様子"| Population
    Building -->|"住宅の様子"| Land
```

## 将来像

```mermaid
flowchart LR
    subgraph Trade["経済活動"]
        Farm
        Production
        Inventory
        Market
        Shop
        Wallet
    end
    subgraph Space["空間"]
        Land
        Building
        Town
    end
    subgraph Residents["住民"]
        Population
        Consumption
    end
    subgraph Insight["環境と分析"]
        World
        Economy
        News
    end

    Production <-->|"原材料、製品"| Inventory
    Shop <-->|"加工品の引当、出庫"| Inventory
    Shop <-->|"売上"| Wallet
    Land -->|"所有権"| Building
    Building -->|"建物"| Town
    Building -->|"住宅供給"| Population
    Building -->|"設備"| Production
    Town -->|"公共施設、景観"| Population
    Population -->|"人口、世帯数"| Consumption
    Consumption -->|"購入"| Market
    Consumption -->|"充足度"| Population
    Market -->|"取引"| Economy
    Economy -->|"物価"| Population
    Economy -->|"経済活動"| Land
    Town -->|"道路、施設"| Land
    Population -->|"周辺人口"| Land
    World -->|"季節、天候"| Farm
    Economy --> News
    Town --> News
```

## 関係の種類

| 上流 → 下流 | 関係 | 境界で行う変換 |
|---|---|---|
| 外部IdP → 全サービス | 順応者 | JWTの利用者ID（`sub`）をPlayerIdとして扱う処理を、HTTPの入口に閉じ込める |
| Player → Land、Inventory、Wallet | 公表された言語 | 登録の事実だけを通知し、付与する内容は受信側が決める |
| Land → Player | 公表された言語 | Playerは、初期付与用の区画の数を登録の定員に読み替える（[ADR 0018](../adr/0018-town-expansion.md)） |
| Land → Farm | 公表された言語 | Farmは「所有者」を「耕作できるプレイヤー」に、用途を「畑を作れるか」に読み替える |
| Farm ↔ Inventory | 公表された言語 | Farmの「作物」をInventoryの「品目」に変換する |
| Land → Wallet | 顧客・供給者 | Landは区画の購入を、Walletの汎用的な確保と支払いに、運営の買い取りを、運営からの支払いに変換する |
| Land ↔ Farm、Production、Shop、Building | 顧客・供給者 | Landは売買の間、区画を止めるよう依頼する。何を「使用中」とするかは各サービスが決め、使用中かどうかだけを答える（[ADR 0017](../adr/0017-land-resale.md)） |
| Land → Production、Shop | 公表された言語 | ProductionとShopは用途を「設備を設置できるか」に読み替える。追加前に決まった所有者は、Landがもう一度知らせる（[ADR 0011](../adr/0011-announce-existing-owners.md)） |
| Production → Inventory、Wallet | 顧客・供給者 | Productionは設置を汎用的な確保と支払いに、製造を汎用的な出庫と入庫に変換する |
| Shop → Inventory、Wallet | 顧客・供給者 | Shopは陳列を汎用的な引当に、住民への販売を代金の確保、引当からの出庫、支払いに変換する（[ADR 0012](../adr/0012-shop-sales.md)、[ADR 0016](../adr/0016-residents-purchases.md)） |
| Population → Shop | 顧客・供給者 | Populationは需要を品目と数に変換して依頼する。どの棚から買うかはShopが決め、買えた数だけを答える（[ADR 0016](../adr/0016-residents-purchases.md)） |
| Market → Inventory、Wallet | 顧客・供給者 | Marketが必要とする操作を、InventoryとWalletが汎用的な引当・確保として提供する |
| Land → Population | 公表された言語 | Populationは、所有者のいる区画の数だけを人口の上限に読み替える。運営が買い取った区画は数えず、所有者は保存しない |
| Population → Wallet | 顧客・供給者 | Populationは人口から1日の金額と残高の上限を計算し、Walletの汎用的な発行に変換する（[ADR 0015](../adr/0015-residents-account.md)） |
| Farm、Production、Shop → Town | 公表された言語 | 外から見える様子だけを知らせる。Townは、作物やレシピの規則を持たない（[ADR 0014](../adr/0014-town-scenery.md)） |
| Population → Town | 公表された言語 | Populationは人口だけを知らせる。Townは、それを道の景観の段階に読み替える（[ADR 0013](../adr/0013-population-and-town.md)） |
| Production、Shop、Town → Land | 公表された言語 | Landは、設備の様子を「設備のある区画か」に、景観の段階を割合に読み替え、参考地価を計算する（[ADR 0020](../adr/0020-reference-price.md)） |
| Land → Shop（参考地価） | 公表された言語 | Shopは、参考地価を同じ価格の棚から売る順だけに使う。届いていなくても販売は止めない |
| Land → Building | 公表された言語 | Buildingは、用途を「住宅を建てられるか」に、参考地価を人が住む家を選ぶ順に読み替える。届いていない区画は最も低いものとして扱う（[ADR 0021](../adr/0021-housing.md)） |
| Building → Wallet | 顧客・供給者 | Buildingは建築費と家賃を、汎用的な確保と支払いに変換する |
| Population → Building | 顧客・供給者 | Populationは日付と人口だけを知らせる。どの家に人が住むかはBuildingが決め、払えた合計だけを答える |
| Building → Population、Town、Land | 公表された言語 | Buildingは、住宅が完成したかだけを知らせる。Populationは人口の上限に、Townは見た目に、Landは参考地価に読み替える。入居の状況は知らせない |
| 各コンテキスト → Economy、News | 公表された言語 | 受信専用とし、元のコンテキストに影響を与えない |

## 境界の判断

- **MarketとEconomy**: 商品ごとの市場価格（直近価格、期間平均）は取引を持つMarketが計算する。物価指数など複数の商品や業種にまたがる指標はEconomyが計算する。
- **LandとBuilding**: Landは区画と権利、Buildingはその上の建物を持つ。Landの「建物」は建物IDの参照だけとする。
- **BuildingとTown**: 建物の状態はBuilding、街区・道路・公共施設と街全体の見え方はTownが持つ。
- **PopulationとConsumption**: Phase 4では、人数、満足度、需要のすべてをPopulationが決める。需要の規則が複雑になったら、Consumptionに分ける（[ADR 0013](../adr/0013-population-and-town.md)）。
- **MarketとShop**: Marketはプレイヤー間の取引、Shopは店舗から住民への販売を扱う（[ADR 0009](../adr/0009-production-and-shop.md)）。
- **畜産**: 担当するコンテキストが決まっていない（[未確定の仕様](../requirements.md#未確定の仕様)の14）。
