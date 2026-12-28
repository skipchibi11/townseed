import { expect, test } from "@playwright/test";
import { join } from "./town";

test("収穫した作物を市場に出し、ほかのプレイヤーが一部を買い、残りを取り下げる", async ({ browser }) => {
  const [seller, buyer] = await Promise.all([join(browser, "売り手"), join(browser, "買い手")]);

  await seller.getByRole("button", { name: "畑を作る" }).click();
  await seller.getByRole("button", { name: "ニンジンを植える" }).click();
  await seller.getByRole("button", { name: "収穫する" }).click();
  await expect(seller.getByRole("listitem").filter({ hasText: /^ニンジン\d/ })).toBeVisible();

  await seller.getByRole("button", { name: "市場", exact: true }).click();
  await seller.getByLabel("出品する品目").selectOption("carrot");
  await seller.getByLabel("1個あたりの販売価格").fill("150");
  await seller.getByLabel("出品する数").fill("3");
  await seller.getByRole("button", { name: "合計450シードで出品する" }).click();
  await expect(seller.getByRole("button", { name: "取り下げる" })).toBeVisible();

  await buyer.getByRole("button", { name: "市場", exact: true }).click();
  const amount = buyer.getByLabel("ニンジンを買う数");
  await amount.fill("2");
  await buyer.getByRole("listitem").filter({ has: amount }).getByRole("button", { name: "買う" }).click();
  await expect(buyer.getByText("購入しました", { exact: true })).toBeVisible();
  await expect(buyer.getByText("残高 700シード")).toBeVisible();

  await expect(seller.getByText("残高 1,300シード")).toBeVisible();
  await seller.getByRole("button", { name: "取り下げる" }).click();
  await expect(seller.getByText("取り下げ済み")).toBeVisible();
});
