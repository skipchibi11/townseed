import { expect, type Page, test } from "@playwright/test";
import { join, selectParcelForSale } from "./town";

/** 石畳になる50人まで増えられるよう、区画の持ち主を増やす。 */
async function addNeighbors(page: Page, count: number) {
  for (let i = 0; i < count; i++) {
    const response = await page.request.post("/api/devidp/token", { data: { name: crypto.randomUUID().slice(0, 32) } });
    const { token } = (await response.json()) as { token: string };
    const registered = await page.request.post("/api/player/v1/players", { headers: { Authorization: `Bearer ${token}` }, data: { displayName: `住人${i}` } });
    expect(registered.status()).toBe(201);
  }
}

/** 栽培と製造を待たずに、ログイン中のプレイヤーの在庫を増やす。 */
async function receive(page: Page, item: string, quantity: number) {
  const token = await page.evaluate(() => sessionStorage.getItem("townseed.token")!);
  const { sub } = JSON.parse(Buffer.from(token.split(".")[1]!, "base64url").toString()) as { sub: string };
  const receiptId = crypto.randomUUID();
  const event = {
    eventId: crypto.randomUUID(), eventType: "inventory.receipt_requested.v1", occurredAt: new Date().toISOString(),
    aggregateId: receiptId, correlationId: crypto.randomUUID(), data: { receiptId, ownerId: sub, item, quantity },
  };
  const response = await page.request.post(`http://127.0.0.1:${process.env.PUBSUB_PORT}/v1/projects/townseed-local/topics/inventory-commands:publish`, {
    data: { messages: [{ data: Buffer.from(JSON.stringify(event)).toString("base64"), orderingKey: receiptId }] },
  });
  expect(response.ok()).toBe(true);
}

test("棚に並べた商品を住民が買い、人口が増えて道が石畳になり、取り下げると戻る", async ({ browser }) => {
  test.setTimeout(240_000); // 1秒がゲーム内の1日で、50人になるまでと戻るまでに、それぞれ2週間ほどかかる
  const [page, visitor] = await Promise.all([join(browser, "商店主"), join(browser, "見物人")]);
  const button = (name: string) => page.getByRole("button", { name, exact: true });
  await Promise.all([page, visitor].map((p) => p.getByRole("button", { name: "街", exact: true }).click()));
  await expect(page.getByText("土の小道", { exact: true })).toBeVisible();
  await expect(page.locator("header").getByText("人口 20人")).toBeVisible();
  const path = await visitor.locator(".canvas canvas").screenshot();

  await addNeighbors(page, 6);
  await selectParcelForSale(page);
  await page.getByLabel(/^商工業地/).check();
  await button("商工業地として500シードで購入する").click();
  await button("200シードで店舗を設置する").click();
  await expect(page.getByText("残高 300シード")).toBeVisible();

  // 5品目のうち3品目で、需要の60%になる
  const goods = [["flour", "小麦粉"], ["tomato_sauce", "トマトソース"], ["strawberry_jam", "イチゴジャム"]] as const;
  await Promise.all(goods.map(([item]) => receive(page, item, 1000)));
  for (const [i, [item, name]] of goods.entries()) {
    const shelf = page.getByRole("listitem", { name: `棚${i + 1}` });
    await button(`棚${i + 1}に並べる`).click();
    await expect(shelf.getByLabel("並べる物").locator(`option[value="${item}"]`)).toBeAttached();
    await shelf.getByLabel("並べる物").selectOption(item);
    await shelf.getByRole("button", { name: "並べる", exact: true }).click();
    await expect(shelf.getByText(new RegExp(`^${name} .+（[1-9]\\d*個売れました）$`))).toBeVisible();
  }

  // 商品を並べていないプレイヤーの画面でも、人口と景観が変わる
  for (const p of [page, visitor]) await p.getByRole("button", { name: "街", exact: true }).click();
  for (const p of [page, visitor]) {
    await expect(p.getByText("石畳の道", { exact: true })).toBeVisible({ timeout: 90_000 });
    await expect(p.locator("header").getByText(/^人口 [5-9]\d人$/)).toBeVisible();
    await expect(p.getByText(/^(6\d|[7-9]\d|100)%$/)).toBeVisible();
  }
  expect(path.equals(await visitor.locator(".canvas canvas").screenshot()), "地図の道も変わる").toBe(false);

  await button("区画").click();
  for (const shelf of [1, 2, 3]) {
    await button(`棚${shelf}を取り下げる`).click();
    await expect(button(`棚${shelf}に並べる`)).toBeVisible();
  }
  await expect(visitor.getByText("土の小道", { exact: true })).toBeVisible({ timeout: 90_000 });
});
