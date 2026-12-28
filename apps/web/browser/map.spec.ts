import { expect, test } from "@playwright/test";
import { join, selectParcelForSale } from "./town";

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

test("住民は道を歩き、動きを減らす設定では立ち止まる", async ({ browser }) => {
  const page = await join(browser, "散歩");
  const map = page.locator(".canvas canvas");
  const before = await map.screenshot();
  await page.waitForTimeout(1000);
  expect(before.equals(await map.screenshot()), "動きを減らす設定では動かない").toBe(true);

  await page.emulateMedia({ reducedMotion: "no-preference" });
  await page.reload();
  await expect(page.getByRole("button", { name: "畑を作る" })).toBeVisible();
  // 選択中の矢印も動くため、矢印のない端の広い範囲を、歩く住民がいるまで見比べる
  const box = (await map.boundingBox())!;
  const clip = { x: box.x, y: box.y, width: box.width * 0.4, height: box.height };
  for (let i = 0; i < 2; i++) await page.getByRole("button", { name: "縮小" }).click();
  await page.waitForTimeout(300); // 縮小が描かれるのを待つ
  const walking = await page.screenshot({ clip });
  await expect.poll(async () => walking.equals(await page.screenshot({ clip }))).toBe(false);
});
