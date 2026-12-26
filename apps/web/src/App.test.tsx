import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { App } from "./App";

// Phaserは描画環境が必要なため、地図はブラウザでの確認に任せる
vi.mock("./TownMap", () => ({ TownMap: () => null }));

type Handler = (init: RequestInit) => { status?: number; body: unknown };
let routes: Record<string, Handler>;
let requests: { route: string; key: string | null }[];

beforeEach(() => {
  requests = [];
  routes = {
    "POST /api/devidp/token": () => ({ body: { token: "t" } }),
    "GET /api/player/v1/players/me": () => ({ body: { id: "dev-a", displayName: "たね" } }),
    "GET /api/land/v1/parcels": () => ({ body: { parcels: [{ id: "parcel", x: 0, y: 0, terrain: "plain", ownership: "mine" }] } }),
    "GET /api/inventory/v1/stocks": () => ({ body: { stocks: [{ item: "wheat_seed", onHand: 3 }] } }),
    "GET /api/farm/v1/crops": () => ({
      body: { crops: [{ id: "wheat", growthDays: 5, produce: 9, seeds: 1 }, { id: "tomato", growthDays: 4, produce: 7, seeds: 1 }] },
    }),
    "GET /api/farm/v1/fields": () => ({
      body: { gameTime: { seconds: 0, rate: 24 }, fields: [{ id: "field", parcelId: "parcel", planting: null }] },
    }),
  };
  vi.stubGlobal("fetch", async (url: string, init: RequestInit = {}) => {
    const route = `${init.method ?? "GET"} ${url}`;
    requests.push({ route, key: new Headers(init.headers).get("Idempotency-Key") });
    const handler = routes[route];
    if (!handler) throw new TypeError(`unexpected request: ${route}`);
    const { status = 200, body } = handler(init);
    return new Response(JSON.stringify(body), { status });
  });
});

afterEach(() => {
  cleanup();
  sessionStorage.clear();
  vi.unstubAllGlobals();
});

test("ログインして名前を登録すると街が表示される", async () => {
  routes["GET /api/player/v1/players/me"] = () => ({ status: 404, body: { error: { code: "not_registered", message: "" } } });
  routes["POST /api/player/v1/players"] = (init) => ({
    status: 201,
    body: { id: "dev-a", displayName: JSON.parse(String(init.body)).displayName },
  });
  render(<App />);

  fireEvent.change(screen.getByLabelText("開発用のログイン名"), { target: { value: "alice" } });
  fireEvent.click(screen.getByRole("button", { name: "ログイン" }));
  fireEvent.change(await screen.findByLabelText("街での名前"), { target: { value: "たね" } });
  fireEvent.click(screen.getByRole("button", { name: "街に参加する" }));

  expect(await screen.findByText("あなたの区画")).toBeTruthy();
});

test("満員で登録できない理由を表示する", async () => {
  sessionStorage.setItem("townseed.token", "t");
  routes["GET /api/player/v1/players/me"] = () => ({ status: 404, body: { error: { code: "not_registered", message: "" } } });
  routes["POST /api/player/v1/players"] = () => ({ status: 409, body: { error: { code: "town_full", message: "街が満員のため登録できません" } } });
  render(<App />);

  fireEvent.change(await screen.findByLabelText("街での名前"), { target: { value: "たね" } });
  fireEvent.click(screen.getByRole("button", { name: "街に参加する" }));

  expect((await screen.findByRole("alert")).textContent).toBe("街が満員のため登録できません");
});

test("種のない作物は植えられない", async () => {
  sessionStorage.setItem("townseed.token", "t");
  render(<App />);

  expect(((await screen.findByRole("button", { name: "小麦を植える" })) as HTMLButtonElement).disabled).toBe(false);
  expect((screen.getByRole("button", { name: "トマトを植える" }) as HTMLButtonElement).disabled).toBe(true);
});

test("種まきの応答がなければ、同じIdempotency-Keyで再送する", async () => {
  sessionStorage.setItem("townseed.token", "t");
  const route = "POST /api/farm/v1/fields/field/plantings";
  render(<App />);
  const button = await screen.findByRole("button", { name: "小麦を植える" });

  fireEvent.click(button);
  await screen.findByText("サーバーに接続できません");
  routes[route] = () => ({ status: 202, body: { id: "p", crop: "wheat", status: "awaiting_seed", startedAt: null, maturesAt: null } });
  await waitFor(() => expect((button as HTMLButtonElement).disabled).toBe(false));
  fireEvent.click(button);

  await waitFor(() => expect(requests.filter((r) => r.route === route)).toHaveLength(2));
  const [first, second] = requests.filter((r) => r.route === route);
  expect(first?.key).toBeTruthy();
  expect(second?.key).toBe(first?.key);
});

test("トークンが無効ならログイン画面に戻る", async () => {
  sessionStorage.setItem("townseed.token", "expired");
  routes["GET /api/player/v1/players/me"] = () => ({ status: 401, body: { error: { code: "unauthenticated", message: "" } } });
  render(<App />);

  expect(await screen.findByLabelText("開発用のログイン名")).toBeTruthy();
  expect(sessionStorage.getItem("townseed.token")).toBeNull();
});
