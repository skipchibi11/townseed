import { expect } from "@playwright/test";
import { join, selectParcelForSale, test } from "./town";

test("人口と需要を確かめられ、区画が売れると人口の上限が増える", async ({ browser }) => {
  const page = await join(browser, "町長");
  const button = (name: string) => page.getByRole("button", { name, exact: true });
  await expect(page.locator("header").getByText(/^人口 [\d,]+人$/)).toBeVisible();
  const limit = async () => Number((await page.getByText(/^[\d,]+人（上限[\d,]+人）$/).textContent())!.match(/上限([\d,]+)/)![1]!.replaceAll(",", ""));

  await button("街").click();
  await expect(page.getByRole("listitem").filter({ hasText: /^イチゴジャム[\d,]+個$/ })).toBeVisible();
  const before = await limit();
  await selectParcelForSale(page);
  await button("農地として500シードで購入する").click();
  await button("街").click();
  await expect.poll(limit).toBeGreaterThanOrEqual(before + 5);
});
