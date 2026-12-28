import { expect, type Page } from "@playwright/test";
import type { Parcel } from "../src/api";
import { expectArtToChange, join, selectParcel, selectParcelForSale, test } from "./town";

test("買った農地を売り出し、ほかのプレイヤーが畑ごと買い、運営に売る", async ({ browser }) => {
  const [seller, buyer] = await Promise.all([join(browser, "地主"), join(browser, "買い手")]);
  const sell = (name: string) => seller.getByRole("button", { name, exact: true });
  const buy = (name: string) => buyer.getByRole("button", { name, exact: true });
  await expect(seller.getByText("最初にもらった区画は売れません")).toBeVisible();

  const before = await owned(seller);
  await selectParcelForSale(seller);
  await sell("農地として500シードで購入する").click();
  await expect(seller.getByText("残高 500シード")).toBeVisible();
  await sell("畑を作る").click();
  await expect(sell("小麦を植える")).toBeVisible();
  const parcel = (await owned(seller)).find((id) => !before.includes(id))!;

  const area = await selectParcel(buyer, (p) => p.id === parcel);
  await expect(buyer.getByText("畑には何も植わっていません")).toBeVisible();
  await expectArtToChange(buyer, area, async () => {
    await seller.getByLabel("売り出し価格（シード）").fill("300");
    await sell("売り出す").click();
  });
  await expect(seller.getByText(/^300シードで売り出しています/)).toBeVisible();
  await expectArtToChange(buyer, area, () => buy("300シードで購入する").click());
  await expect(buyer.getByText("残高 700シード")).toBeVisible();
  await expect(buy("小麦を植える")).toBeEnabled();
  await expect(seller.getByText("残高 800シード")).toBeVisible();
  await expect(seller.getByText("ほかのプレイヤーの農地です")).toBeVisible();

  await buy("運営に250シードで売る").click();
  await expectArtToChange(buyer, area, () => buy("売却する").click());
  await expect(buyer.getByText("残高 950シード")).toBeVisible();
  await expect(buyer.getByText("運営が販売している区画です")).toBeVisible();

  await buy("取引履歴").click();
  for (const name of ["区画の購入", "運営への区画の売却"]) await expect(buyer.getByRole("listitem").filter({ hasText: name })).toBeVisible();
  await sell("取引履歴").click();
  await expect(seller.getByRole("listitem").filter({ hasText: "区画の売却" })).toBeVisible();
});

async function owned(page: Page): Promise<string[]> {
  const response = await page.waitForResponse((r) => r.url().endsWith("/api/land/v1/parcels") && r.ok());
  return ((await response.json()) as { parcels: Parcel[] }).parcels.filter((p) => p.ownership === "mine").map((p) => p.id);
}
