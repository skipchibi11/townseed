import type { CropId, Display, GameTime, House, LandUse, Listing, Order, Planting, Run, Scenery, Shop, Transaction, Workshop } from "./api";

export const DAY = 24 * 60 * 60;

export const cropNames: Record<CropId, string> = {
  carrot: "ニンジン",
  potato: "ジャガイモ",
  tomato: "トマト",
  wheat: "小麦",
  strawberry: "イチゴ",
};

export const goodsNames: Record<string, string> = {
  flour: "小麦粉",
  bread: "パン",
  tomato_sauce: "トマトソース",
  vegetable_soup: "野菜スープ",
  strawberry_jam: "イチゴジャム",
};

export const landUseNames: Record<LandUse, string> = { farmland: "農地", business: "商工業地", residential: "住宅地" };

export function itemName(item: string): string {
  const crop = item.replace(/_seed$/, "") as CropId;
  const name = cropNames[crop] ?? goodsNames[item] ?? item;
  return item.endsWith("_seed") ? `${name}の種` : name;
}

/** サーバーから得たゲーム内時間を、受信後の経過時間で進める。表示専用で、判定はサーバーが行う。 */
export function advance(time: GameTime, elapsedMs: number): number {
  return Math.floor(time.seconds + (elapsedMs / 1000) * time.rate);
}

export function formatGameTime(seconds: number): string {
  const pad = (n: number) => String(n).padStart(2, "0");
  const inDay = seconds % DAY;
  return `${Math.floor(seconds / DAY) + 1}日目 ${pad(Math.floor(inDay / 3600))}:${pad(Math.floor((inDay % 3600) / 60))}`;
}

type Growth = Pick<Planting, "startedAt" | "maturesAt">;

/** 成熟までの割合（0〜1）。成長が始まっていなければ0。 */
export function growth(planting: Growth, now: number): number {
  return progress(planting.startedAt, planting.maturesAt, now);
}

/** 始まりから終わりまでの割合（0〜1）。始まっていなければ0。 */
export function progress(start: number | null, end: number | null, now: number): number {
  if (start === null || end === null) return 0;
  return Math.min(1, Math.max(0, (now - start) / (end - start)));
}

/** ゲーム内の秒数を、現実時間のおよその長さで表す。 */
export function formatDuration(seconds: number, rate: number): string {
  const minutes = Math.max(1, Math.ceil(seconds / rate / 60));
  const hours = Math.floor(minutes / 60);
  return `約${hours > 0 ? `${hours}時間` : ""}${minutes % 60 > 0 ? `${minutes % 60}分` : ""}`;
}

/** 成熟までの現実時間を表す。 */
export function formatRemaining(planting: Planting, now: number, rate: number): string {
  const left = (planting.maturesAt ?? now) - now;
  return left <= 0 ? "収穫できます" : `あと${formatDuration(left, rate)}`;
}

export function formatMoney(amount: number): string {
  return `${amount.toLocaleString("ja-JP")}シード`;
}

/** 入力された金額や数量を整数にする。1以上の整数として正確に扱えなければnull。 */
export function parseAmount(text: string): number | null {
  if (!/^[0-9]+$/.test(text)) return null;
  const value = Number(text);
  return value >= 1 && Number.isSafeInteger(value) ? value : null;
}

export function listingStatus({ status, rejectReason }: Listing): string {
  switch (status) {
    case "reserving":
      return "在庫を確認しています";
    case "open":
      return "販売中";
    case "withdrawing":
      return "取り下げています";
    case "withdrawn":
      return "取り下げ済み";
    case "sold_out":
      return "完売";
    case "rejected":
      return rejectReason === "insufficient_stock" ? "在庫が足りず、出品できませんでした" : "出品できない品目でした";
  }
}

export function orderStatus({ status, cancelReason }: Order): string {
  switch (status) {
    case "completed":
      return "購入しました";
    case "compensating":
      return "取り消しています";
    case "cancelled":
      if (cancelReason === "goods_unavailable") return "商品を受け取れず、取り消しました";
      return cancelReason === "insufficient_funds" ? "残高が足りず、取り消しました" : "口座がなく、取り消しました";
    default:
      return "手続き中";
  }
}

export function transactionName({ reason, amount }: Transaction): string {
  switch (reason) {
    case "starter_funds":
      return "初期資金";
    case "parcel_purchase":
      return "区画の購入";
    case "parcel_sale":
      return amount > 0 ? "区画の売却" : "区画の購入";
    case "parcel_buyback":
      return "運営への区画の売却";
    case "workshop_installation":
      return "加工場の設置";
    case "shop_installation":
      return "店舗の設置";
    case "house_construction":
      return "住宅の建築";
    case "house_rent":
      return "家賃";
    case "shop_sale":
      return "店舗の売り上げ";
    case "sales_tax":
      return "売上税";
    case "goods_purchase":
      return amount > 0 ? "商品の売り上げ" : "商品の購入";
    default:
      return "その他";
  }
}

export type TileLook = "grass" | "sale" | "water" | "owned" | "business" | "residential" | "soil" | "sprout" | "growing" | "mature";

/** 畑の見た目。畑がなければ、何もない区画（owned）。 */
export function fieldLook(field: { planting: Growth | null } | undefined, now: number): TileLook {
  if (!field) return "owned";
  if (!field.planting) return "soil";
  const progress = growth(field.planting, now);
  if (progress >= 1) return "mature";
  return progress >= 0.4 ? "growing" : "sprout";
}

/** 製造が終わっていないか。 */
export const isRunActive = ({ status }: Run) => status === "awaiting_materials" || status === "in_progress" || status === "storing";

/** 棚を使っているか。 */
export const isDisplayActive = ({ status }: Display) => status === "reserving" || status === "open" || status === "withdrawing";

/** 地図に描く設備。設置の手続きが終わるまでは描かない。 */
export type Facilities = { workshop?: "idle" | "working"; shop?: "empty" | "stocked" };

export function facilitiesLook(workshop: Workshop | undefined, shop: Shop | undefined): Facilities {
  const installed = (facility: Workshop | Shop) => facility.status === "paying" || facility.status === "ready";
  return {
    ...(workshop && installed(workshop) && { workshop: workshop.run && isRunActive(workshop.run) ? "working" : "idle" }),
    ...(shop && installed(shop) && { shop: shop.displays.some(isDisplayActive) ? "stocked" : "empty" }),
  };
}

/** 地図に描く住宅。代金の確保を待つ間は、まだ描かない。 */
export type HouseLook = "building" | "completed";

export function houseLook(house: House | undefined): HouseLook | undefined {
  return house?.status === "building" || house?.status === "completed" ? house.status : undefined;
}

/** ほかのプレイヤーの住宅の見た目。 */
export function neighborHouse({ houses }: Scenery, parcelId: string): HouseLook | undefined {
  const house = houses.find((h) => h.parcelId === parcelId);
  return house && (house.completed ? "completed" : "building");
}

/** ほかのプレイヤーの設備の見た目。 */
export function neighborFacilities({ workshops, shops }: Scenery, parcelId: string): Facilities {
  const workshop = workshops.find((w) => w.parcelId === parcelId);
  const shop = shops.find((s) => s.parcelId === parcelId);
  return {
    ...(workshop && { workshop: workshop.working ? "working" : "idle" }),
    ...(shop && { shop: shop.stocked ? "stocked" : "empty" }),
  };
}
