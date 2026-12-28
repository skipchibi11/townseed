import { defineConfig } from "@playwright/test";

const url = "http://127.0.0.1:15173";

// サービスのポートは、make test-browser が環境変数で渡す
export default defineConfig({
  testDir: "browser",
  timeout: 60_000,
  expect: { timeout: 15_000 },
  fullyParallel: true,
  forbidOnly: true,
  reporter: "list",
  use: {
    baseURL: url,
    channel: "chrome", // インストール済みのGoogle Chromeを使う
    // CIにはGPUがなく、WebGLをCPUで描くと時間切れになるため、PhaserにCanvasで描かせる
    launchOptions: { args: process.env.CI ? ["--disable-gpu", "--disable-software-rasterizer", "--disable-3d-apis"] : [] },
    viewport: { width: 1200, height: 800 },
    contextOptions: { reducedMotion: "reduce" }, // 地図の矢印を止め、絵の変化だけを比べられるようにする
    actionTimeout: 15_000,
    trace: "retain-on-failure",
  },
  // 人口と景観は街全体で共通なので、ほかのテストの地図が変わらないよう、growthは最後に実行する
  projects: [
    { name: "play", testIgnore: "growth.spec.ts" },
    { name: "growth", testMatch: "growth.spec.ts", dependencies: ["play"] },
  ],
  webServer: { command: "npm run dev -- --mode browser --host 127.0.0.1 --port 15173 --strictPort", url, reuseExistingServer: false },
});
