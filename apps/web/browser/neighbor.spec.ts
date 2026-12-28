import { expect, test } from "@playwright/test";
import type { Parcel } from "../src/api";
import { expectArtToChange, join, selectParcel } from "./town";

test("ほかのプレイヤーの畑が、作られ、育つ様子のまま地図に見える", async ({ browser }) => {
  const [farmer, visitor] = await Promise.all([join(browser, "農家"), join(browser, "お隣")]);
  const response = await farmer.waitForResponse((r) => r.url().endsWith("/api/land/v1/parcels") && r.ok());
  const field = ((await response.json()) as { parcels: Parcel[] }).parcels.find((p) => p.ownership === "mine")!;

  const area = await selectParcel(visitor, (p) => p.id === field.id);
  await expect(visitor.getByText("ほかのプレイヤーの農地です")).toBeVisible();
  await expect(visitor.getByText("まだ畑はありません")).toBeVisible();

  await expectArtToChange(visitor, area, () => farmer.getByRole("button", { name: "畑を作る" }).click());
  await expect(visitor.getByText("畑には何も植わっていません")).toBeVisible();
  await expectArtToChange(visitor, area, () => farmer.getByRole("button", { name: "小麦を植える" }).click());
  await expect(visitor.getByText(/^小麦が(育って|実って)います$/)).toBeVisible();
  await expect(visitor.getByRole("button", { name: "収穫する" })).toHaveCount(0);
});
