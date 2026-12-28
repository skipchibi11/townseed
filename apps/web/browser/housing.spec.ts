import { expect } from "@playwright/test";
import { expectArtToChange, join, selectParcelForSale, test } from "./town";

test("住宅地を買って家を建て、住民から家賃を受け取る", async ({ browser }) => {
  test.setTimeout(120_000);
  const page = await join(browser, "大家");
  const button = (name: string) => page.getByRole("button", { name, exact: true });
  const area = await selectParcelForSale(page);
  await page.getByLabel(/^住宅地/).check();
  await expectArtToChange(page, area, () => button("住宅地として500シードで購入する").click());

  await expect(button("300シードで住宅を建てる")).toBeEnabled();
  await expectArtToChange(page, area, async () => {
    await button("300シードで住宅を建てる").click();
    await expect(page.getByText(/^住宅を建てています/)).toBeVisible();
  });
  await expectArtToChange(page, area, () => expect(page.locator("p").filter({ hasText: /^(住民が住んでいます|空き家です)$/ })).toBeVisible());

  // 住民は20人以上いるので、街で1軒だけの家には必ず住む
  // 1日が1秒で進む環境では、人口の日付が遅れることがあり、家賃は完成した日の次の日から始まる
  await expect(page.locator("p").filter({ hasText: "住民が住んでいます" })).toBeVisible({ timeout: 60_000 });
  await button("取引履歴").click();
  await expect(page.getByRole("listitem").filter({ hasText: "住宅の建築" })).toBeVisible();
  await expect(page.getByRole("listitem").filter({ hasText: "家賃" }).first()).toBeVisible(); // 残高が変わると読み直される
});
