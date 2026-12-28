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
