import { test as base, type Browser, expect, type Page } from "@playwright/test";
import type { Parcel } from "../src/api";
import { toView } from "../src/streets";
import { TILE_H, TILE_W } from "../src/tileArt";

/** 終わったテストの画面を閉じる。残すと、描画と通信を続けて、ほかのテストを遅くする。失敗したときは、調べるために残す。 */
export const test = base.extend<{ closePages: void }>({
  closePages: [
    async ({ browser }, use, info) => {
      await use();
      if (info.status === info.expectedStatus) await Promise.all(browser.contexts().map((context) => context.close()));
    },
    { auto: true },
  ],
});

/** 新しいプレイヤーとして参加し、街の画面を開く。 */
export async function join(browser: Browser, name: string): Promise<Page> {
  const page = await (await browser.newContext()).newPage();
  page.on("pageerror", (error) => {
    throw error;
  });
  await page.goto("/");
  await page.getByLabel("開発用のログイン名").fill(crypto.randomUUID().slice(0, 32));
  await page.getByRole("button", { name: "ログイン" }).click();
  await page.getByLabel("街での名前").fill(name);
  await page.getByRole("button", { name: "街に参加する" }).click();
  await expect(page.getByText("残高 1,000シード")).toBeVisible();
  await expect(page.getByRole("button", { name: "畑を作る" })).toBeVisible();
  await expect(page.locator(".canvas canvas")).toBeVisible();
  return page;
}

type Area = { x: number; y: number; width: number; height: number };

/** 自分の区画から最も近い販売中の区画を選ぶ。その区画の地面の範囲を返す。 */
export async function selectParcelForSale(page: Page): Promise<Area> {
  const area = await selectParcel(page, (p) => p.ownership === "none" && p.price !== null);
  await expect(page.getByText("運営が販売している区画です")).toBeVisible();
  return area;
}

/** 条件に合う、自分の区画から最も近い区画を、地図の上でクリックする。その区画の地面の範囲を返す。 */
export async function selectParcel(page: Page, matches: (parcel: Parcel) => boolean): Promise<Area> {
  // 最初は自分の区画が中央に、3倍で表示される。等倍まで縮小しても中央は変わらない
  for (let i = 0; i < 2; i++) await page.getByRole("button", { name: "縮小" }).click();
  const response = await page.waitForResponse((r) => r.url().endsWith("/api/land/v1/parcels") && r.ok());
  const { parcels } = (await response.json()) as { parcels: Parcel[] };
  const mine = parcels.find((p) => p.ownership === "mine")!;
  const home = toView(mine.x, mine.y);
  const offsets = parcels
    .filter(matches)
    .map((p) => toView(p.x, p.y))
    .map(({ u, v }) => ({ x: ((u - home.u - (v - home.v)) * TILE_W) / 2, y: ((u - home.u + (v - home.v)) * TILE_H) / 2 }));
  const nearest = offsets.sort((a, b) => Math.hypot(a.x, a.y) - Math.hypot(b.x, b.y))[0]!;
  const map = (await page.locator(".canvas").boundingBox())!;
  const x = map.x + map.width / 2 + nearest.x;
  const y = map.y + map.height / 2 + nearest.y;
  await page.mouse.click(x, y);
  // 選択中の矢印の動きを絵の変化と取り違えないよう、矢印のある上側は含めない
  return { x: x - TILE_W / 2, y: y - TILE_H / 2, width: TILE_W, height: TILE_H };
}

/** 区画の絵が、操作の結果として変わることを確かめる。 */
export async function expectArtToChange(page: Page, clip: Area, action: () => Promise<void>) {
  const before = await page.screenshot({ clip });
  expect(before.equals(await page.screenshot({ clip })), "操作する前の絵は変わらない").toBe(true);
  await action();
  await expect.poll(async () => before.equals(await page.screenshot({ clip })), { message: "操作した後に絵が変わる" }).toBe(false);
}
