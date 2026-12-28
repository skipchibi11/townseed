import { expect, test } from "@playwright/test";
import { join } from "./town";

test("ログアウトして別の人でログインすると、その人の画面になる", async ({ browser }) => {
  const page = await join(browser, "みひろ");
  const button = (name: string) => page.getByRole("button", { name, exact: true });
  const header = page.locator("header .player");
  const login = async (name: string) => {
    await page.getByLabel("開発用のログイン名").fill(name);
    await page.keyboard.press("Enter");
  };
  const second = `chibi-${crypto.randomUUID().slice(0, 8)}`;

  await expect(header).toHaveText("みひろ");
  await button("ログアウト").click();
  await login(second);
  await page.getByLabel("街での名前").fill("ちび");
  await button("街に参加する").click();
  await expect(header).toHaveText("ちび");

  await page.reload();
  await expect(header).toHaveText("ちび");
  await button("ログアウト").click();
  await page.reload();
  await login(second);
  await expect(header).toHaveText("ちび");
});
