import react from "@vitejs/plugin-react";
import { loadEnv } from "vite";
import { defineConfig } from "vitest/config";

const services = { farm: "8081", player: "8082", land: "8083", inventory: "8084", wallet: "8086", market: "8087", production: "8088", shop: "8089", devidp: "8090", town: "8091", population: "8092", building: "8093" };

export default defineConfig(({ mode }) => {
  // ポートはリポジトリ直下の .env で変更できる
  const env = loadEnv(mode, "../..", Object.keys(services).map((name) => `${name.toUpperCase()}_PORT`));
  const proxy = Object.fromEntries(
    Object.entries(services).map(([name, port]) => [
      `/api/${name}`,
      {
        target: `http://127.0.0.1:${env[`${name.toUpperCase()}_PORT`] ?? port}`,
        rewrite: (path: string) => path.slice(`/api/${name}`.length),
      },
    ]),
  );
  return {
    plugins: [react()],
    // 開発サーバーを動かしたままブラウザのテストを実行できるよう、キャッシュを分ける
    cacheDir: mode === "browser" ? "node_modules/.vite-browser" : undefined,
    server: { proxy },
    build: { chunkSizeWarningLimit: 1600 }, // Phaserは分割して遅延読み込みする
    test: { environment: "happy-dom", include: ["src/**/*.test.{ts,tsx}"] },
  };
});
