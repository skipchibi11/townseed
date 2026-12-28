import { expect } from "@playwright/test";
import { expectArtToChange, join, selectParcelForSale, test } from "./town";

test("商工業地を買い、小麦からパンを作り、店舗で売る", async ({ browser }) => {
  const page = await join(browser, "パン屋");
  const button = (name: string) => page.getByRole("button", { name, exact: true });
  const parcel = (text: string | RegExp) => page.locator(".parcels button").filter({ hasText: text });

  await button("畑を作る").click();
  await button("小麦を植える").click();
  const area = await selectParcelForSale(page);
  await page.getByLabel(/^商工業地/).check();
  await expectArtToChange(page, area, () => button("商工業地として500シードで購入する").click());

  await expect(button("200シードで加工場を設置する")).toBeEnabled();
  await expectArtToChange(page, area, async () => {
    await button("200シードで加工場を設置する").click();
    await expect(page.getByLabel("作る物")).toBeVisible();
  });
  await expectArtToChange(page, area, async () => {
    await button("200シードで店舗を設置する").click();
    await expect(button("棚1に並べる")).toBeVisible();
  });
  await expect(page.getByText("残高 100シード")).toBeVisible();

  await parcel(/小麦|収穫/).click();
  await button("収穫する").click();
  await parcel("加工場").click();
  await button("製造を始める").click();
  await expect(page.getByText("小麦粉3個が完成し、在庫に入りました")).toBeVisible();
  await page.getByLabel("作る物").selectOption("bread");
  await button("製造を始める").click();
  await expect(page.getByText("パン3個が完成し、在庫に入りました")).toBeVisible();

  await button("棚1に並べる").click();
  await page.getByLabel(/^並べる数/).fill("2");
  await button("並べる").click();
  await expect(page.getByText("空いています。パン2個が完売しました")).toBeVisible();
  await expect(page.getByText("残高 172シード")).toBeVisible(); // 80シードの売り上げから、10%の売上税を引いた額

  await button("取引履歴").click();
  for (const name of ["区画の購入", "加工場の設置", "店舗の設置", "店舗の売り上げ", "売上税"]) {
    await expect(page.getByRole("listitem").filter({ hasText: name }).first()).toBeVisible(); // 1個ずつ売れると、売り上げと税は2件になる
  }

  await page.setViewportSize({ width: 390, height: 844 });
  await button("区画").click();
  await expect(button("棚3に並べる")).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth - innerWidth), "スマホの幅で横にはみ出さない").toBeLessThanOrEqual(0);
});
