import type { CropId, Field, GameTime, Planting } from "./api";

export const DAY = 24 * 60 * 60;

export const cropNames: Record<CropId, string> = {
  carrot: "ニンジン",
  potato: "ジャガイモ",
  tomato: "トマト",
  wheat: "小麦",
  strawberry: "イチゴ",
};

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

export type TileLook = "grass" | "water" | "owned" | "other" | "soil" | "sprout" | "growing" | "mature";

export function fieldLook(field: Field | undefined, now: number): TileLook {
  if (!field) return "owned";
  if (!field.planting) return "soil";
  const progress = growth(field.planting, now);
  if (progress >= 1) return "mature";
  return progress >= 0.4 ? "growing" : "sprout";
}
