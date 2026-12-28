import { expect, type Page } from "@playwright/test";
import { join, selectParcelForSale, test } from "./town";

test("地図で区画を選んだ後に拡大や縮小をしても、選んだ区画は変わらない", async ({ browser }) => {
  const page = await join(browser, "旅人");
  await selectParcelForSale(page);
  // 選んだ区画が変わると、用途の選択は最初に戻る
  const business = page.getByLabel(/^商工業地/);
  await business.check();

  for (const name of ["拡大", "拡大", "縮小", "縮小"]) {
    await page.getByRole("button", { name }).click();
    await page.waitForTimeout(200); // 地図は次の描画のときに入力を処理する
    await expect(business).toBeChecked({ timeout: 1000 });
  }
});

/** ほかのテストのプレイヤーの畑が変わっても、地図の絵が変わらないよう、街の更新を止める。 */
async function stopUpdates(page: Page) {
  await page.route("**/api/**", () => {}); // 応答を返さない
  await page.waitForTimeout(500); // すでに送った要求の結果が描かれるのを待つ
}

test("住民は道を歩き、動きを減らす設定では立ち止まる", async ({ browser }) => {
  const page = await join(browser, "散歩");
  const map = page.locator(".canvas canvas");
  await stopUpdates(page);
  const before = await map.screenshot();
  await page.waitForTimeout(1000);
  expect(before.equals(await map.screenshot()), "動きを減らす設定では動かない").toBe(true);

  await page.unrouteAll({ behavior: "ignoreErrors" });
  await page.emulateMedia({ reducedMotion: "no-preference" });
  await page.reload();
  await expect(page.getByRole("button", { name: "畑を作る" })).toBeVisible();
  // 選択中の矢印も動くため、矢印のない端の広い範囲を、歩く住民がいるまで見比べる
  const box = (await map.boundingBox())!;
  const clip = { x: box.x, y: box.y, width: box.width * 0.4, height: box.height };
  for (let i = 0; i < 2; i++) await page.getByRole("button", { name: "縮小" }).click();
  await stopUpdates(page); // 縮小が描かれるのも待つ
  const walking = await page.screenshot({ clip });
  await expect.poll(async () => walking.equals(await page.screenshot({ clip }))).toBe(false);
});
