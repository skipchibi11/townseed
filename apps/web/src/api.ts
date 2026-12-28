// 各サービスのAPI。型は contracts/openapi に合わせる。

export type CropId = "carrot" | "potato" | "tomato" | "wheat" | "strawberry";

export type Crop = { id: CropId; growthSeconds: number; produce: number; seeds: number };

export type LandUse = "farmland" | "business" | "residential";

export type Parcel = {
  id: string;
  x: number;
  y: number;
  terrain: "plain" | "water";
  ownership: "none" | "mine" | "other";
  /** 用途。所有者がいない区画ではnull。 */
  use: LandUse | null;
  /** 運営の販売価格か、ほかのプレイヤーの売り出し価格。今は購入できない区画ではnull。 */
  price: number | null;
  /** 場所の良さの目安。川と、まだ計算していない区画ではnull。 */
  referencePrice: number | null;
  /** 直近の売買価格。売買されたことがなければnull。 */
  lastSalePrice: number | null;
  /** 自分の区画を売るための情報。ほかの区画と、売れない初期区画ではnull。 */
  resale: { askingPrice: number | null; buybackPrice: number; inProgress: boolean } | null;
};

/** 購入して持っている区画の数と上限。初期区画は数えない。 */
export type Holdings = { purchased: number; limit: number };

export type ParcelPurchase = {
  id: string;
  parcelId: string;
  use: LandUse;
  price: number;
  status: "preparing" | "pending" | "paying" | "completed" | "cancelled";
  cancelReason: "insufficient_funds" | "account_not_found" | "in_use" | null;
};

export type Planting = {
  id: string;
  crop: CropId;
  status: "awaiting_seed" | "growing" | "harvested" | "rejected";
  startedAt: number | null;
  maturesAt: number | null;
};

export type Field = { id: string; parcelId: string; planting: Planting | null };

export type GameTime = { seconds: number; rate: number };

export type Player = { id: string; displayName: string };

export type Stock = { item: string; onHand: number; reserved: number; available: number };

export type Account = { balance: number; held: number; available: number };

export type Transaction = { id: number; amount: number; reason: string; occurredAt: string };

export type Listing = {
  id: string;
  item: string;
  unitPrice: number;
  quantity: number;
  remaining: number;
  status: "reserving" | "open" | "withdrawing" | "withdrawn" | "sold_out" | "rejected";
  rejectReason: "insufficient_stock" | "unknown_item" | null;
  mine: boolean;
};

export type Order = {
  id: string;
  listingId: string;
  item: string;
  quantity: number;
  total: number;
  status: "pending" | "funds_held" | "goods_transferred" | "compensating" | "completed" | "cancelled";
  cancelReason: "insufficient_funds" | "account_not_found" | "goods_unavailable" | null;
};

export type MarketPrice = { item: string; lastPrice: number; averagePrice: number | null; volume: number };

export type Recipe = { id: string; ingredients: { item: string; quantity: number }[]; output: number; seconds: number };

export type Run = {
  id: string;
  recipe: string;
  batches: number;
  output: number;
  status: "awaiting_materials" | "in_progress" | "storing" | "completed" | "rejected";
  startedAt: number | null;
  completesAt: number | null;
};

export type Workshop = {
  id: string;
  parcelId: string;
  status: "pending" | "paying" | "ready" | "cancelled";
  /** 最新の製造。終わったものを含む。 */
  run: Run | null;
};

export type Production = { price: number; workshops: Workshop[]; recipes: Recipe[]; maxSeconds: number | null };

export type Goods = { item: string; basePrice: number };

export type Display = {
  id: string;
  shelf: number;
  item: string;
  unitPrice: number;
  quantity: number;
  remaining: number;
  status: "reserving" | "open" | "withdrawing" | "withdrawn" | "sold_out" | "rejected";
};

export type Shop = {
  id: string;
  parcelId: string;
  status: "pending" | "paying" | "ready" | "cancelled";
  /** 棚ごとに最新の商品。終わったものを含む。 */
  displays: Display[];
};

/** 自分の店舗と、店舗の規則。 */
export type Retail = { price: number; shelves: number; salesTaxPercent: number; shops: Shop[]; goods: Goods[] };

export type House = {
  id: string;
  parcelId: string;
  status: "pending" | "building" | "completed" | "cancelled";
  startedAt: number | null;
  completesAt: number | null;
  /** 最後に家賃を計算した日に、住民が住んでいたか。 */
  occupied: boolean;
};

/** 自分の住宅と、住宅の規則。secondsは建築にかかるゲーム内の秒数。 */
export type Housing = { price: number; seconds: number; rent: number; residentsPerHouse: number; houses: House[] };

/** 道の景観の段階。1が土の小道、2が石畳、3が街灯と花壇、4がベンチと噴水。 */
export type Stage = 1 | 2 | 3 | 4;

/** 全員に見える街の様子。所有者、在庫、売り上げ、入居の状況は含まない。 */
export type Scenery = {
  /** nextAtは次の段階になる人口。最後の段階ではnull。 */
  landscape: { stage: Stage; nextAt: number | null };
  /** 作物がなければ、crop、startedAt、maturesAtはnull。 */
  fields: { parcelId: string; crop: CropId | null; startedAt: number | null; maturesAt: number | null }[];
  workshops: { parcelId: string; working: boolean }[];
  /** visitsは、住民が買い物に来た回数の合計。 */
  shops: { parcelId: string; stocked: boolean; visits: number }[];
  /** completedがfalseなら建築中。 */
  houses: { parcelId: string; completed: boolean }[];
};

/** 街全体の人口。satisfactionは前の日の満足度（%）で、買い物の記録がなければnull。 */
export type Population = {
  population: number;
  limit: number;
  satisfaction: number | null;
  /** 住民が今日1日に欲しがる数。 */
  demands: { item: string; quantity: number }[];
};

export class ApiError extends Error {
  readonly status: number;
  readonly code: string;

  constructor(status: number, code: string, message: string) {
    super(message);
    this.status = status;
    this.code = code;
  }
}

export type Api = ReturnType<typeof createApi>;

export function createApi(token: string) {
  async function call<T>(method: string, path: string, body?: unknown, headers: Record<string, string> = {}): Promise<T> {
    let response: Response;
    try {
      response = await fetch(`/api${path}`, {
        method,
        headers: { Authorization: `Bearer ${token}`, "Content-Type": "application/json", ...headers },
        body: body === undefined ? undefined : JSON.stringify(body),
      });
    } catch {
      throw new ApiError(0, "network", "サーバーに接続できません");
    }
    const payload = await response.json().catch(() => null);
    if (!response.ok) {
      const error = payload?.error;
      throw new ApiError(response.status, error?.code ?? "unknown", error?.message ?? "サーバーに接続できません");
    }
    return payload as T;
  }

  // keyは、応答を受け取れずに再送しても二重に処理されないようにするための値。再送では同じ値を渡す
  const post = <T,>(path: string, key: string, body?: unknown) => call<T>("POST", path, body, { "Idempotency-Key": key });

  return {
    async me(): Promise<Player | null> {
      try {
        return await call<Player>("GET", "/player/v1/players/me");
      } catch (error) {
        if (error instanceof ApiError && error.code === "not_registered") return null;
        throw error;
      }
    },
    register: (displayName: string) => call<Player>("POST", "/player/v1/players", { displayName }),
    land: () => call<{ parcels: Parcel[]; holdings: Holdings }>("GET", "/land/v1/parcels"),
    population: () => call<Population>("GET", "/population/v1/population"),
    scenery: () => call<Scenery>("GET", "/town/v1/scenery"),
    stocks: async () => (await call<{ stocks: Stock[] }>("GET", "/inventory/v1/stocks")).stocks,
    crops: async () => (await call<{ crops: Crop[] }>("GET", "/farm/v1/crops")).crops,
    fields: () => call<{ gameTime: GameTime; fields: Field[] }>("GET", "/farm/v1/fields"),
    createField: (parcelId: string) => call<Field>("POST", "/farm/v1/fields", { parcelId }),
    plant: (fieldId: string, crop: CropId, key: string) => post<Planting>(`/farm/v1/fields/${fieldId}/plantings`, key, { crop }),
    harvest: (plantingId: string) => call<Planting>("POST", `/farm/v1/plantings/${plantingId}/harvest`),
    /** 運営が販売する区画では用途を、売り出し中の区画では画面に表示した価格を指定する。 */
    purchaseParcel: (parcelId: string, request: { use: LandUse } | { price: number }, key: string) =>
      post<ParcelPurchase>(`/land/v1/parcels/${parcelId}/purchases`, key, request),
    offerParcel: (parcelId: string, price: number) => call<Parcel>("PUT", `/land/v1/parcels/${parcelId}/asking-price`, { price }),
    withdrawParcel: (parcelId: string) => call<Parcel>("DELETE", `/land/v1/parcels/${parcelId}/asking-price`),
    sellToOperator: (parcelId: string, key: string) => post<ParcelPurchase>(`/land/v1/parcels/${parcelId}/buybacks`, key),
    purchase: (id: string) => call<ParcelPurchase>("GET", `/land/v1/purchases/${id}`),
    async production(): Promise<Production> {
      const [{ price, workshops }, { recipes, maxSeconds }] = await Promise.all([
        call<{ price: number; workshops: Workshop[] }>("GET", "/production/v1/workshops"),
        call<{ recipes: Recipe[]; maxSeconds: number | null }>("GET", "/production/v1/recipes"),
      ]);
      return { price, workshops, recipes, maxSeconds };
    },
    installWorkshop: (parcelId: string, key: string) => post<Workshop>("/production/v1/workshops", key, { parcelId }),
    startRun: (workshopId: string, recipe: string, batches: number, key: string) =>
      post<Run>(`/production/v1/workshops/${workshopId}/runs`, key, { recipe, batches }),
    housing: () => call<Housing>("GET", "/building/v1/houses"),
    buildHouse: (parcelId: string, key: string) => post<House>("/building/v1/houses", key, { parcelId }),
    async retail(): Promise<Retail> {
      const [{ price, shelves, salesTaxPercent, shops }, { goods }] = await Promise.all([
        call<Omit<Retail, "goods">>("GET", "/shop/v1/shops"),
        call<{ goods: Goods[] }>("GET", "/shop/v1/goods"),
      ]);
      return { price, shelves, salesTaxPercent, shops, goods };
    },
    installShop: (parcelId: string, key: string) => post<Shop>("/shop/v1/shops", key, { parcelId }),
    placeDisplay: (shopId: string, display: Pick<Display, "shelf" | "item" | "unitPrice" | "quantity">, key: string) =>
      post<Display>(`/shop/v1/shops/${shopId}/displays`, key, display),
    withdrawDisplay: (displayId: string) => call<Display>("POST", `/shop/v1/displays/${displayId}/withdrawal`),
    /** 登録の直後で、口座がまだなければnull。 */
    async account(): Promise<Account | null> {
      try {
        return await call<Account>("GET", "/wallet/v1/account");
      } catch (error) {
        if (error instanceof ApiError && error.code === "account_not_found") return null;
        throw error;
      }
    },
    transactions: (before?: number) =>
      call<{ transactions: Transaction[]; nextBefore: number | null }>(
        "GET",
        `/wallet/v1/account/transactions${before === undefined ? "" : `?before=${before}`}`,
      ),
    listings: async (item: string) =>
      (await call<{ listings: Listing[] }>("GET", `/market/v1/listings${item ? `?item=${encodeURIComponent(item)}` : ""}`)).listings,
    myListings: async () => (await call<{ listings: Listing[] }>("GET", "/market/v1/listings/mine")).listings,
    orders: async () => (await call<{ orders: Order[] }>("GET", "/market/v1/orders")).orders,
    marketPrices: async () => (await call<{ marketPrices: MarketPrice[] }>("GET", "/market/v1/market-prices")).marketPrices,
    createListing: (item: string, unitPrice: number, quantity: number, key: string) =>
      post<Listing>("/market/v1/listings", key, { item, unitPrice, quantity }),
    withdraw: (listingId: string) => call<Listing>("POST", `/market/v1/listings/${listingId}/withdrawal`),
    placeOrder: (listingId: string, quantity: number, key: string) =>
      post<Order>(`/market/v1/listings/${listingId}/orders`, key, { quantity }),
  };
}

/** 開発用IdPからトークンを得る。本番では外部IdPのログインに置き換える。 */
export async function devLogin(name: string): Promise<string> {
  const response = await fetch("/api/devidp/token", { method: "POST", body: JSON.stringify({ name }) });
  if (!response.ok) throw new ApiError(response.status, "login_failed", "ログインできませんでした");
  return ((await response.json()) as { token: string }).token;
}
