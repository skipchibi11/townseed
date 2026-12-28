import { expect } from "@playwright/test";
import type { Scenery } from "../src/api";
import { join, test } from "./town";

test("人口に応じて、道の景観が4段階で変わる", async ({ browser }) => {
  const page = await join(browser, "庭師");
  const map = page.locator(".canvas canvas");
  // 人口が増えるのを待たずに確かめるため、Townの答えのうち景観だけを差し替える
  let landscape: Scenery["landscape"] = { stage: 1, nextAt: 50 };
  await page.route("**/api/town/v1/scenery", async (route) => {
    const response = await route.fetch();
    await route.fulfill({ response, json: { ...(await response.json()), landscape } });
  });
  await page.getByRole("button", { name: "街", exact: true }).click();

  const seen: Buffer[] = [];
  for (const [stage, nextAt, name] of [[1, 50, "土の小道"], [2, 150, "石畳の道"], [3, 400, "街灯と花壇のある道"], [4, null, "ベンチと噴水のある道"]] as const) {
    landscape = { stage, nextAt };
    await expect(page.getByText(name, { exact: true })).toBeVisible();
    await page.waitForTimeout(300); // 地図は次の描画のときに変わる
    const art = await map.screenshot();
    expect(seen.some((before) => before.equals(art)), name).toBe(false);
    seen.push(art);
  }
  await page.unrouteAll({ behavior: "ignoreErrors" }); // 途中の通信が残ったまま終わると、テスト全体が止まる
});
