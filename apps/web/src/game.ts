import type { CropId, Field, GameTime, LandUse, Listing, Order, Planting, Transaction } from "./api";

export const DAY = 24 * 60 * 60;

export const cropNames: Record<CropId, string> = {
  carrot: "ニンジン",
  potato: "ジャガイモ",
  tomato: "トマト",
  wheat: "小麦",
  strawberry: "イチゴ",
};

export const landUseNames: Record<LandUse, string> = { farmland: "農地", business: "商工業地" };

export function itemName(item: string): string {
  const crop = item.replace(/_seed$/, "") as CropId;
  const name = cropNames[crop] ?? item;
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

/** 成熟までの割合（0〜1）。成長が始まっていなければ0。 */
export function growth(planting: Planting, now: number): number {
  if (planting.startedAt === null || planting.maturesAt === null) return 0;
  return Math.min(1, Math.max(0, (now - planting.startedAt) / (planting.maturesAt - planting.startedAt)));
}

/** 成熟までの現実時間を表す。 */
export function formatRemaining(planting: Planting, now: number, rate: number): string {
  const minutes = Math.ceil(((planting.maturesAt ?? now) - now) / rate / 60);
  if (minutes <= 0) return "収穫できます";
  const hours = Math.floor(minutes / 60);
  return `あと約${hours > 0 ? `${hours}時間` : ""}${minutes % 60 > 0 || hours === 0 ? `${minutes % 60}分` : ""}`;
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
    case "goods_purchase":
      return amount > 0 ? "商品の売り上げ" : "商品の購入";
    default:
      return "その他";
  }
}

export type TileLook = "grass" | "sale" | "water" | "owned" | "other" | "soil" | "sprout" | "growing" | "mature";

export function fieldLook(field: Field | undefined, now: number): TileLook {
  if (!field) return "owned";
  if (!field.planting) return "soil";
  const progress = growth(field.planting, now);
  if (progress >= 1) return "mature";
  return progress >= 0.4 ? "growing" : "sprout";
}
