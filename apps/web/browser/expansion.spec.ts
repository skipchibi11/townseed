import { expect } from "@playwright/test";
import type { Holdings, Parcel } from "../src/api";
import { join, selectParcel, test } from "./town";

test("街が広がると、地図に新しい区画と道が増え、選んで購入の画面を開ける", async ({ browser }) => {
  const page = await join(browser, "開拓者");
  // 100人以上の登録を待たずに確かめるため、Landの答えに、広がった分の区画を足す
  let rows = 0;
  await page.route("**/api/land/v1/parcels", async (route) => {
    const response = await route.fetch();
    const { parcels, holdings } = (await response.json()) as { parcels: Parcel[]; holdings: Holdings };
    const bottom = Math.max(...parcels.map((p) => p.y)) + 1;
    const added = Array.from({ length: rows * 16 }, (_, i): Parcel => {
      const [x, y] = [i % 16, bottom + Math.floor(i / 16)];
      return { id: `new-${x}-${y}`, x, y, terrain: x === 8 ? "water" : "plain", ownership: "none", use: null, price: x > 8 ? 500 : null, referencePrice: null, lastSalePrice: null, resale: null };
    });
    await route.fulfill({ response, json: { parcels: [...parcels, ...added], holdings } });
  });
  const map = page.locator(".canvas canvas");
  await page.getByRole("button", { name: "縮小" }).click();
  await page.waitForTimeout(300); // 地図は次の描画のときに変わる

  const before = await map.screenshot();
  rows = 8;
  await expect(page.getByText("街が広がり、新しい区画ができました")).toBeVisible();
  await page.waitForTimeout(300);
  expect(before.equals(await map.screenshot()), "新しい区画が描かれる").toBe(false);

  await page.getByRole("button", { name: "拡大" }).click();
  await selectParcel(page, (p) => p.id.startsWith("new-") && p.price !== null);
  await expect(page.getByText("運営が販売している区画です")).toBeVisible();
  await expect(page.getByText("購入した区画 0/10")).toBeVisible();
});
