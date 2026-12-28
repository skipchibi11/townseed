import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { App } from "./App";
import type { MapShop } from "./residents";
import type { Tile } from "./TownMap";

// Phaserは描画環境が必要なため、地図はブラウザでの確認に任せる
vi.mock("./TownMap", () => ({
  TownMap: ({ tiles, shops, onSelect }: { tiles: Tile[]; shops: MapShop[]; onSelect: (id: string) => void }) => (
    <>
      {tiles.map((tile) => <button key={tile.id} type="button" onClick={() => onSelect(tile.id)}>{[`地図 ${tile.id} ${tile.look}`, tile.crop, tile.facilities?.workshop, tile.facilities?.shop, tile.house, tile.look !== "sale" && !tile.mine && "他", tile.offered && "売"].filter(Boolean).join(" ")}</button>)}
      <output>{JSON.stringify(shops)}</output>
    </>
  ),
}));

type Reply = { status?: number; body: unknown };
type Handler = (init: RequestInit) => Reply | Promise<Reply>;
let routes: Record<string, Handler>;
let requests: { route: string; key: string | null; body?: unknown }[];

beforeEach(() => {
  requests = [];
  routes = {
    "POST /api/devidp/token": () => ({ body: { token: "t" } }),
    "GET /api/player/v1/players/me": () => ({ body: { id: "dev-a", displayName: "たね" } }),
    "GET /api/land/v1/parcels": () => ({ body: { parcels: [{ id: "parcel", x: 0, y: 0, terrain: "plain", ownership: "mine", use: "farmland", price: null, referencePrice: 500, lastSalePrice: null }] } }),
    "GET /api/inventory/v1/stocks": () => ({ body: { stocks: [{ item: "wheat_seed", onHand: 3, reserved: 0, available: 3 }] } }),
    "GET /api/wallet/v1/account": () => ({ body: { balance: 1000, held: 0, available: 1000 } }),
    "GET /api/wallet/v1/account/transactions": () => ({ body: { transactions: [], nextBefore: null } }),
    "GET /api/market/v1/listings": () => ({ body: { listings: [] } }),
    "GET /api/market/v1/listings/mine": () => ({ body: { listings: [] } }),
    "GET /api/market/v1/orders": () => ({ body: { orders: [] } }),
    "GET /api/market/v1/market-prices": () => ({ body: { marketPrices: [] } }),
    "GET /api/production/v1/workshops": () => ({ body: { gameTime: { seconds: 0, rate: 24 }, price: 200, workshops: [] } }),
    "GET /api/production/v1/recipes": () => ({
      body: {
        recipes: [
          { id: "flour", ingredients: [{ item: "wheat", quantity: 6 }], output: 3, seconds: 43_200 },
          { id: "vegetable_soup", ingredients: [{ item: "potato", quantity: 3 }, { item: "carrot", quantity: 3 }], output: 2, seconds: 43_200 },
        ],
      },
    }),
    "GET /api/shop/v1/shops": () => ({ body: { gameTime: { seconds: 0, rate: 24 }, price: 200, shelves: 3, salesTaxPercent: 10, shops: [] } }),
    "GET /api/shop/v1/goods": () => ({ body: { goods: [{ item: "flour", basePrice: 22 }, { item: "bread", basePrice: 40 }] } }),
    "GET /api/town/v1/scenery": () => ({ body: { landscape: { stage: 1, nextAt: 50 }, fields: [], workshops: [], shops: [], houses: [] } }),
    "GET /api/building/v1/houses": () => ({
      body: { gameTime: { seconds: 0, rate: 24 }, price: 300, seconds: 259_200, rent: 20, residentsPerHouse: 15, houses: [] },
    }),
    "GET /api/population/v1/population": () => ({
      body: { population: 20, limit: 25, satisfaction: null, demands: [{ item: "bread", quantity: 4 }] },
    }),
    "GET /api/farm/v1/crops": () => ({
      body: { crops: [{ id: "wheat", growthSeconds: 259_200, produce: 9, seeds: 1 }, { id: "tomato", growthSeconds: 172_800, produce: 7, seeds: 1 }] },
    }),
    "GET /api/farm/v1/fields": () => ({
      body: { gameTime: { seconds: 0, rate: 24 }, fields: [{ id: "field", parcelId: "parcel", planting: null }] },
    }),
  };
  vi.stubGlobal("fetch", async (url: string, init: RequestInit = {}) => {
    const route = `${init.method ?? "GET"} ${url}`;
    requests.push({ route, key: new Headers(init.headers).get("Idempotency-Key"), body: init.body });
    const handler = routes[route];
    if (!handler) throw new TypeError(`unexpected request: ${route}`);
    const { status = 200, body } = await handler(init);
    const defaults = route === "GET /api/land/v1/parcels" ? { holdings: { purchased: 0, limit: 10 } } : {};
    return new Response(JSON.stringify({ ...defaults, ...(body as object) }), { status });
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

test("登録していない名前でログインしても、別の名前でやり直せる", async () => {
  sessionStorage.setItem("townseed.token", "typo");
  routes["GET /api/player/v1/players/me"] = () => ({ status: 404, body: { error: { code: "not_registered", message: "" } } });
  render(<App />);

  fireEvent.click(await screen.findByRole("button", { name: "別の名前でログインする" }));

  expect(screen.getByLabelText("開発用のログイン名")).toBeTruthy();
  expect(screen.queryByText(/ログインの有効期限が切れました/)).toBeNull();
  expect(sessionStorage.getItem("townseed.token")).toBeNull();
});

test("前の人の登録の結果が遅れて届いても、次の人の画面に出さない", async () => {
  const notRegistered = () => ({ status: 404, body: { error: { code: "not_registered", message: "" } } });
  let finish = (_: Reply) => {};
  sessionStorage.setItem("townseed.token", "first");
  routes["GET /api/player/v1/players/me"] = notRegistered;
  routes["POST /api/player/v1/players"] = () => new Promise((resolve) => (finish = resolve));
  render(<App />);
  fireEvent.change(await screen.findByLabelText("街での名前"), { target: { value: "前の人" } });
  fireEvent.click(screen.getByRole("button", { name: "街に参加する" }));
  fireEvent.click(screen.getByRole("button", { name: "別の名前でログインする" }));
  fireEvent.change(screen.getByLabelText("開発用のログイン名"), { target: { value: "second" } });
  fireEvent.click(screen.getByRole("button", { name: "ログイン" }));
  await screen.findByLabelText("街での名前");

  finish({ status: 201, body: { id: "dev-first", displayName: "前の人" } });
  await new Promise((resolve) => setTimeout(resolve, 50));

  expect(screen.getByLabelText("街での名前")).toBeTruthy();
  expect(screen.queryByText("前の人")).toBeNull();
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
  expect(screen.getByText(/ログインの有効期限が切れました/)).toBeTruthy();
  expect(sessionStorage.getItem("townseed.token")).toBeNull();
});

const button = (name: string | RegExp) => screen.getByRole("button", { name }) as HTMLButtonElement;
const land = { x: 1, y: 0, terrain: "plain", price: null, referencePrice: 500, lastSalePrice: null };
const listing = { id: "l", item: "wheat", unitPrice: 30, quantity: 10, remaining: 10, status: "open", rejectReason: null, mine: false };
const order = { id: "o", listingId: "l", item: "wheat", quantity: 3, total: 90, status: "completed", cancelReason: null };

async function openTown(panel?: string) {
  sessionStorage.setItem("townseed.token", "t");
  render(<App />);
  await screen.findByRole("button", { name: "市場" });
  if (panel) fireEvent.click(button(panel));
}

test("出品中の種は、植えられる数に含めない", async () => {
  routes["GET /api/inventory/v1/stocks"] = () => ({ body: { stocks: [{ item: "wheat_seed", onHand: 3, reserved: 3, available: 0 }] } });
  await openTown();

  expect(button("小麦を植える").disabled).toBe(true);
});

test("選んだ区画の畑を操作する", async () => {
  routes["GET /api/land/v1/parcels"] = () => ({
    body: { parcels: [{ ...land, id: "parcel", ownership: "mine", use: "farmland" }, { ...land, id: "second", ownership: "mine", use: "farmland" }] },
  });
  routes["GET /api/farm/v1/fields"] = () => ({
    body: {
      gameTime: { seconds: 0, rate: 24 },
      fields: [{ id: "field", parcelId: "parcel", planting: null }, { id: "field2", parcelId: "second", planting: null }],
    },
  });
  const route = "POST /api/farm/v1/fields/field2/plantings";
  routes[route] = () => ({ status: 202, body: { id: "p", crop: "wheat", status: "growing", startedAt: 0, maturesAt: 100 } });
  await openTown();

  fireEvent.click(button("地図 second soil"));
  fireEvent.click(button("小麦を植える"));

  await waitFor(() => expect(requests.some((r) => r.route === route)).toBe(true));
});

test.each([
  ["農地", "farmland", "畑を作る"],
  ["商工業地", "business", "加工場を置くと、作物から加工品を作れます"],
  ["住宅地", "residential", "完成まで約3時間かかります。途中で取り消せません"],
])("区画を%sとして購入し、結果を表示する", async (name, use, shown) => {
  let bought = false;
  routes["GET /api/land/v1/parcels"] = () => ({
    body: {
      parcels: [
        { ...land, id: "parcel", ownership: "mine", use: "farmland" },
        bought ? { ...land, id: "east", ownership: "mine", use } : { ...land, id: "east", ownership: "none", use: null, price: 500 },
      ],
    },
  });
  const purchase = { id: "buy", parcelId: "east", use, price: 500, status: "pending", cancelReason: null };
  routes["POST /api/land/v1/parcels/east/purchases"] = () => {
    bought = true;
    return { status: 202, body: purchase };
  };
  routes["GET /api/land/v1/purchases/buy"] = () => ({ body: { ...purchase, status: "completed" } });
  await openTown();

  fireEvent.click(button("地図 east sale"));
  fireEvent.click(screen.getByLabelText(new RegExp(`^${name}`)));
  fireEvent.click(button(`${name}として500シードで購入する`));

  expect(await screen.findByText("区画を購入しました")).toBeTruthy();
  expect(await screen.findByText(shown)).toBeTruthy();
  expect(requests.find((r) => r.route === "POST /api/land/v1/parcels/east/purchases")?.body).toBe(JSON.stringify({ use }));
});

test("持てる区画の上限に達すると、理由を示して購入できないようにする", async () => {
  routes["GET /api/land/v1/parcels"] = () => ({
    body: { parcels: [{ ...land, id: "east", ownership: "none", use: null, price: 500 }], holdings: { purchased: 10, limit: 10 } },
  });
  await openTown();
  fireEvent.click(button("地図 east sale"));
  expect(screen.getByText("購入した区画は、1人10区画まで持てます")).toBeTruthy();
  expect(button("農地として500シードで購入する").hasAttribute("disabled")).toBe(true);
});

test("参考地価と直近の売買価格を表示する", async () => {
  routes["GET /api/land/v1/parcels"] = () => ({
    body: {
      parcels: [
        { ...land, id: "east", ownership: "none", use: null, price: 500, referencePrice: 625, lastSalePrice: 1250 },
        { ...land, id: "new", ownership: "none", use: null, price: 500, referencePrice: null },
        { ...land, id: "river", terrain: "water", ownership: "none", use: null, referencePrice: null },
      ],
    },
  });
  await openTown();
  const value = (name: string) => screen.getByText(name).nextElementSibling?.textContent;

  fireEvent.click(button("地図 east sale"));
  expect(value("参考地価")).toBe("625シード");
  expect(value("直近の売買価格")).toBe("1,250シード");

  fireEvent.click(button("地図 new sale"));
  expect(value("参考地価")).toBe("計算中");
  expect(value("直近の売買価格")).toBe("なし");

  fireEvent.click(screen.getByRole("button", { name: /^地図 river/ }));
  expect(screen.queryByText("参考地価")).toBeNull();
});

test("街が広がると知らせる", async () => {
  await openTown();
  expect(screen.queryByText("街が広がり、新しい区画ができました")).toBeNull();
  const home = { ...land, id: "parcel", ownership: "mine", use: "farmland" };
  routes["GET /api/land/v1/parcels"] = () => ({ body: { parcels: [home, { ...land, id: "new", y: 16, ownership: "none", use: null, price: 500 }] } });
  expect(await screen.findByText("街が広がり、新しい区画ができました", {}, { timeout: 8000 })).toBeTruthy();
}, 10_000);

const workshop = { id: "w", parcelId: "shop", price: 200, status: "ready", cancelReason: null, run: null };

/** 商工業地を選んだ状態にし、サーバーが返す加工場を入れ替える関数を返す。 */
async function openWorkshop(first: object | null) {
  let current = first;
  routes["GET /api/land/v1/parcels"] = () => ({ body: { parcels: [{ ...land, id: "shop", ownership: "mine", use: "business" }] } });
  routes["GET /api/production/v1/workshops"] = () => ({
    body: { gameTime: { seconds: 0, rate: 24 }, price: 200, workshops: current ? [current] : [] },
  });
  await openTown();
  return (next: object) => {
    current = next;
  };
}

test("加工場を設置する", async () => {
  const change = await openWorkshop(null);
  routes["POST /api/production/v1/workshops"] = (init) => {
    expect(JSON.parse(String(init.body))).toEqual({ parcelId: "shop" });
    change({ ...workshop, status: "paying" });
    return { status: 202, body: { ...workshop, status: "pending" } };
  };

  fireEvent.click(button("200シードで加工場を設置する"));

  expect(await screen.findByLabelText("作る物")).toBeTruthy(); // 支払いの完了を待たずに使える
  expect(screen.queryByRole("button", { name: "畑を作る" })).toBeNull();
});

test("材料がそろう回数だけ製造でき、進み具合を表示する", async () => {
  routes["GET /api/inventory/v1/stocks"] = () => ({ body: { stocks: [{ item: "wheat", onHand: 20, reserved: 8, available: 12 }] } });
  const change = await openWorkshop(workshop);
  const run = { id: "r", workshopId: "w", recipe: "flour", batches: 2, output: 6, status: "in_progress", rejectReason: null, startedAt: 0, completesAt: 2 * 86400 };
  routes["POST /api/production/v1/workshops/w/runs"] = (init) => {
    expect(JSON.parse(String(init.body))).toEqual({ recipe: "flour", batches: 2 });
    change({ ...workshop, run });
    return { status: 202, body: { ...run, status: "awaiting_materials", startedAt: null, completesAt: null } };
  };
  const batches = screen.getByLabelText(/まとめて作る回数/);

  fireEvent.change(batches, { target: { value: "3" } });
  expect(button("材料が足りません").disabled).toBe(true);
  fireEvent.change(batches, { target: { value: "11" } });
  expect(button("製造を始める").disabled).toBe(true);
  fireEvent.change(batches, { target: { value: "2" } });
  fireEvent.click(button("製造を始める"));

  expect(await screen.findByText("小麦粉6個: あと約2時間")).toBeTruthy();
  expect(screen.queryByLabelText("作る物")).toBeNull();
});

test.each([
  ["completed", "小麦粉3個が完成し、在庫に入りました"],
  ["rejected", "材料が足りず、小麦粉の製造を始められませんでした"],
])("終わった製造（%s）の結果を示し、次を始められる", async (status, shown) => {
  await openWorkshop({ ...workshop, run: { id: "r", recipe: "flour", batches: 1, output: 3, status, startedAt: 0, completesAt: 86400 } });

  expect(screen.getByText(shown)).toBeTruthy();
  expect(screen.getByLabelText("作る物")).toBeTruthy();
});

test("Productionに接続できなくても、ほかは操作できる", async () => {
  routes["GET /api/production/v1/recipes"] = () => ({ status: 503, body: null });
  await openWorkshop(workshop);

  expect(screen.getByText("加工場の情報を取得できません")).toBeTruthy();
  expect(button("市場")).toBeTruthy();
});

const house = { id: "h", parcelId: "lot", price: 300, status: "building", cancelReason: null, startedAt: 0, completesAt: 3 * 86400, occupied: false };

/** 住宅地を選んだ状態にし、サーバーが返す住宅を入れ替える関数を返す。 */
async function openHouse(first: object | null) {
  let current = first;
  routes["GET /api/land/v1/parcels"] = () => ({ body: { parcels: [{ ...land, id: "lot", ownership: "mine", use: "residential", resale: { askingPrice: null, buybackPrice: 250, inProgress: false } }] } });
  const { body } = routes["GET /api/building/v1/houses"]!({}) as { body: object };
  routes["GET /api/building/v1/houses"] = () => ({ body: { ...body, houses: current ? [current] : [] } });
  await openTown();
  return (next: object) => {
    current = next;
  };
}

test("住宅を建て、進み具合を示す", async () => {
  const change = await openHouse(null);
  routes["POST /api/building/v1/houses"] = (init) => {
    expect(JSON.parse(String(init.body))).toEqual({ parcelId: "lot" });
    change(house);
    return { status: 202, body: { ...house, status: "pending", startedAt: null, completesAt: null } };
  };
  expect(button("地図 lot residential")).toBeTruthy();

  fireEvent.click(button("300シードで住宅を建てる"));

  expect(await screen.findByText("住宅を建てています: あと約3時間")).toBeTruthy();
  expect(screen.getByLabelText("建築の進み具合")).toBeTruthy();
  expect(button("地図 lot residential building")).toBeTruthy();
  expect(requests.find((r) => r.route === "POST /api/building/v1/houses")?.key).toBeTruthy();
  expect(screen.queryByRole("button", { name: "畑を作る" })).toBeNull();
  expect(screen.getByText("建築中は売れません。住宅も一緒に渡します")).toBeTruthy();
});

test.each([
  ["完成して住民がいる", { status: "completed", occupied: true }, "住民が住んでいます", "地図 lot residential completed"],
  ["空き家", { status: "completed" }, "空き家です", "地図 lot residential completed"],
  ["期限を過ぎた建築", { completesAt: 0 }, "住宅を建てています: まもなく完成します", "地図 lot residential building"],
  ["手続き中", { status: "pending", startedAt: null, completesAt: null }, "住宅の建築の手続き中です", "地図 lot residential"],
  ["取り消し", { status: "cancelled", startedAt: null, completesAt: null }, "代金を確保できず、住宅を建てられませんでした", "地図 lot residential"],
])("住宅の状態を示す: %s", async (_name, change, shown, tile) => {
  await openHouse({ ...house, ...change });
  expect(screen.getByText(shown)).toBeTruthy();
  expect(button(tile)).toBeTruthy();
});

test("残高が足りなければ、住宅を建てられない", async () => {
  routes["GET /api/wallet/v1/account"] = () => ({ body: { balance: 299, held: 0, available: 299 } });
  await openHouse(null);
  expect(button("300シードで住宅を建てる").disabled).toBe(true);
  expect(screen.getByText("残高が足りません")).toBeTruthy();
});

test("Buildingに接続できなくても、ほかの操作はできる", async () => {
  routes["GET /api/land/v1/parcels"] = () => ({ body: { parcels: [{ ...land, id: "lot", ownership: "mine", use: "residential" }] } });
  routes["GET /api/building/v1/houses"] = () => ({ status: 503, body: null });
  await openTown();
  expect(screen.getByText("住宅の情報を取得できません")).toBeTruthy();
  expect(button("市場")).toBeTruthy();
});

const shop = { id: "s", parcelId: "shop", price: 200, status: "ready", cancelReason: null, displays: [] as object[] };
const display = { id: "d", shopId: "s", shelf: 1, item: "bread", unitPrice: 38, quantity: 12, remaining: 7, status: "open", rejectReason: null };

/** 商工業地を選んだ状態にし、サーバーが返す店舗を入れ替える関数を返す。 */
async function openShop(first: object | null) {
  let current = first;
  routes["GET /api/shop/v1/shops"] = () => ({
    body: { gameTime: { seconds: 0, rate: 24 }, price: 200, shelves: 3, salesTaxPercent: 10, shops: current ? [current] : [] },
  });
  await openWorkshop(null);
  return (next: object) => {
    current = next;
  };
}

test("店舗を設置する", async () => {
  const change = await openShop(null);
  routes["POST /api/shop/v1/shops"] = (init) => {
    expect(JSON.parse(String(init.body))).toEqual({ parcelId: "shop" });
    change({ ...shop, status: "paying" });
    return { status: 202, body: { ...shop, status: "pending" } };
  };

  fireEvent.click(button("200シードで店舗を設置する"));

  expect(await screen.findByRole("button", { name: "棚3に並べる" })).toBeTruthy(); // 支払いの完了を待たずに使える
  expect(screen.getByText(/街全体で安い棚から順に買います。同じ価格なら、参考地価の高い店舗が先です/)).toBeTruthy();
  expect(screen.getByText(/代金の10%（端数は切り捨て）を売上税として/)).toBeTruthy();
});

test("基準価格と在庫の範囲で、空いた棚に並べる", async () => {
  routes["GET /api/inventory/v1/stocks"] = () => ({
    body: { stocks: [{ item: "bread", onHand: 12, reserved: 4, available: 8 }, { item: "wheat", onHand: 9, reserved: 0, available: 9 }] },
  });
  const change = await openShop(shop);
  routes["POST /api/shop/v1/shops/s/displays"] = (init) => {
    expect(JSON.parse(String(init.body))).toEqual({ shelf: 2, item: "bread", unitPrice: 38, quantity: 8 });
    const placed = { ...display, shelf: 2, quantity: 8, remaining: 8, status: "reserving" };
    change({ ...shop, displays: [placed] });
    return { status: 202, body: placed };
  };

  fireEvent.click(button("棚2に並べる"));
  expect([...(screen.getByLabelText("並べる物") as HTMLSelectElement).options].map((o) => o.value)).toEqual(["bread"]);
  const price = screen.getByLabelText("1個の価格（40シードまで）");
  const quantity = screen.getByLabelText("並べる数（8個まで）") as HTMLInputElement;
  expect(quantity.value).toBe("8");
  fireEvent.change(price, { target: { value: "41" } });
  expect(button("並べる").disabled).toBe(true);
  fireEvent.change(price, { target: { value: "38" } });
  fireEvent.change(quantity, { target: { value: "9" } });
  expect(button("並べる").disabled).toBe(true);
  fireEvent.change(quantity, { target: { value: "8" } });
  fireEvent.click(button("並べる"));

  expect(await screen.findByText("パン8個の在庫を確認しています")).toBeTruthy();
  expect(screen.queryByLabelText("並べる物")).toBeNull();
});

test("売れ行きを示し、販売中の棚を取り下げる", async () => {
  const change = await openShop({ ...shop, displays: [display, { ...display, id: "d2", shelf: 2, remaining: 0, status: "sold_out" }] });
  routes["POST /api/shop/v1/displays/d/withdrawal"] = () => {
    change({ ...shop, displays: [{ ...display, status: "withdrawn" }] });
    return { status: 202, body: { ...display, status: "withdrawing" } };
  };

  expect(screen.getByText("パン 1個38シード、残り7個（5個売れました）")).toBeTruthy();
  expect(screen.getByText("空いています。パン12個が完売しました")).toBeTruthy();
  expect(screen.queryByRole("button", { name: "棚1に並べる" })).toBeNull();
  fireEvent.click(button("棚1を取り下げる"));

  expect(await screen.findByText("空いています。パンは5個売れ、残りを在庫に戻しました")).toBeTruthy();
});

test("Shopに接続できなくても、加工場は操作できる", async () => {
  routes["GET /api/shop/v1/goods"] = () => ({ status: 503, body: null });
  await openWorkshop(workshop);

  expect(screen.getByText("店舗の情報を取得できません")).toBeTruthy();
  expect(screen.getByLabelText("作る物")).toBeTruthy();
});

const offer = { askingPrice: null as number | null, buybackPrice: 250, inProgress: false };

/** 購入した農地「east」を持つ街を開く。 */
async function openOwnLand() {
  let current: object = { ...land, id: "east", ownership: "mine", use: "farmland", resale: offer };
  routes["GET /api/land/v1/parcels"] = () => ({ body: { parcels: [current, { ...land, id: "home", ownership: "mine", use: "farmland", resale: null }] } });
  await openTown();
  return (next: object) => {
    current = { ...current, ...next };
  };
}

test("自分の区画に価格を付けて売り出し、取り下げる。売れたら知らせる", async () => {
  const change = await openOwnLand();
  routes["PUT /api/land/v1/parcels/east/asking-price"] = (init) => {
    change({ resale: { ...offer, askingPrice: JSON.parse(String(init.body)).price } });
    return { body: {} };
  };
  routes["DELETE /api/land/v1/parcels/east/asking-price"] = () => {
    change({ resale: offer });
    return { body: {} };
  };
  const price = screen.getByLabelText("売り出し価格（シード）");
  fireEvent.change(price, { target: { value: "0" } });
  expect(button("売り出す").disabled).toBe(true);
  fireEvent.change(price, { target: { value: "700" } });
  fireEvent.click(button("売り出す"));

  expect(await screen.findByText(/^700シードで売り出しています/)).toBeTruthy();
  expect(button("地図 east owned 売")).toBeTruthy();
  fireEvent.click(button("売り出しをやめる"));
  await waitFor(() => expect(button("売り出す")).toBeTruthy());
  expect(screen.getByText("売り出しをやめました")).toBeTruthy();

  fireEvent.change(price, { target: { value: "800" } });
  fireEvent.click(button("売り出す"));
  await screen.findByText(/^800シードで売り出しています/);
  change({ ownership: "other", resale: null });
  expect(await screen.findByText("売り出していた区画が売れました", undefined, { timeout: 8000 })).toBeTruthy();
}, 15_000);

test("運営への売却は、確認してから申し込み、使用中なら理由を表示する", async () => {
  await openOwnLand();
  const purchase = { id: "b", parcelId: "east", use: "farmland", price: 250, status: "preparing", cancelReason: null };
  routes["POST /api/land/v1/parcels/east/buybacks"] = () => ({ status: 202, body: purchase });
  routes["GET /api/land/v1/purchases/b"] = () => ({ body: { ...purchase, status: "cancelled", cancelReason: "in_use" } });

  fireEvent.click(button("運営に250シードで売る"));
  expect(requests.some((r) => r.route.endsWith("/buybacks"))).toBe(false);
  fireEvent.click(button("やめる"));
  fireEvent.click(button("運営に250シードで売る"));
  fireEvent.click(button("売却する"));

  expect(await screen.findByText(/^区画を使っているため、売れませんでした/)).toBeTruthy();
});

test("初期区画と、手続き中の区画は売れない", async () => {
  const change = await openOwnLand();
  change({ resale: { ...offer, inProgress: true } });
  fireEvent.click(button("地図 home owned"));
  expect(await screen.findByText("最初にもらった区画は売れません")).toBeTruthy();
  fireEvent.click(button("地図 east owned"));
  expect(await screen.findByText(/^売買の手続き中です/, undefined, { timeout: 8000 })).toBeTruthy();
  expect(screen.queryByLabelText("売り出し価格（シード）")).toBeNull();
}, 15_000);

test.each([
  ["completed", null, "区画を購入しました"],
  ["cancelled", "in_use", "区画が使用中のため、購入を取り消しました"],
])("売り出し中の区画を、表示した価格で購入する（%s）", async (status, cancelReason, shown) => {
  routes["GET /api/land/v1/parcels"] = () => ({ body: { parcels: [{ ...land, id: "east", ownership: "other", use: "business", price: 700, resale: null }] } });
  const purchase = { id: "buy", parcelId: "east", use: "business", price: 700, status: "preparing", cancelReason: null };
  const route = "POST /api/land/v1/parcels/east/purchases";
  routes[route] = () => ({ status: 202, body: purchase });
  routes["GET /api/land/v1/purchases/buy"] = () => ({ body: { ...purchase, status, cancelReason } });
  await openTown();

  fireEvent.click(button(/^地図 east business .*売$/));
  fireEvent.click(button("700シードで購入する"));

  expect(await screen.findByText(shown)).toBeTruthy();
  expect(requests.find((r) => r.route === route)?.body).toBe(JSON.stringify({ price: 700 }));
});

test("残高が足りない区画は購入できない", async () => {
  routes["GET /api/wallet/v1/account"] = () => ({ body: { balance: 1000, held: 600, available: 400 } });
  routes["GET /api/land/v1/parcels"] = () => ({ body: { parcels: [{ ...land, id: "east", ownership: "none", price: 500 }] } });
  await openTown();

  fireEvent.click(button("地図 east sale"));

  expect(button("農地として500シードで購入する").disabled).toBe(true);
  expect(screen.getByText("残高が足りません")).toBeTruthy();
});

test("Walletに接続できなくても、農園は操作できる", async () => {
  routes["GET /api/wallet/v1/account"] = () => ({ status: 503, body: null });
  await openTown();

  expect(screen.getByText("残高を取得できません")).toBeTruthy();
  expect(button("小麦を植える").disabled).toBe(false);
});

test("数を選んで注文する。応答がなければ同じキーで再送する", async () => {
  routes["GET /api/market/v1/listings"] = () => ({ body: { listings: [listing, { ...listing, id: "own", mine: true }] } });
  const route = "POST /api/market/v1/listings/l/orders";
  await openTown("市場");

  fireEvent.change(await screen.findByLabelText("小麦を買う数"), { target: { value: "11" } });
  expect(button("買う").disabled).toBe(true);
  fireEvent.change(screen.getByLabelText("小麦を買う数"), { target: { value: "3" } });
  expect(screen.getByText("合計90シード")).toBeTruthy();
  fireEvent.click(button("買う"));
  await screen.findByText("サーバーに接続できません");

  let body: unknown;
  routes[route] = (init) => {
    body = JSON.parse(String(init.body));
    return { status: 202, body: { ...order, status: "pending" } };
  };
  await waitFor(() => expect(button("買う").disabled).toBe(false));
  fireEvent.click(button("買う"));

  expect(await screen.findByText(/注文を受け付けました/)).toBeTruthy();
  expect(body).toEqual({ quantity: 3 });
  const [first, second] = requests.filter((r) => r.route === route);
  expect(first?.key).toBeTruthy();
  expect(second?.key).toBe(first?.key);
});

test("使える在庫の範囲で出品する", async () => {
  const route = "POST /api/market/v1/listings";
  let body: unknown;
  routes[route] = (init) => {
    body = JSON.parse(String(init.body));
    return { status: 202, body: { ...listing, status: "reserving", mine: true } };
  };
  await openTown("市場");

  fireEvent.change(await screen.findByLabelText("出品する品目"), { target: { value: "wheat_seed" } });
  fireEvent.change(screen.getByLabelText("1個あたりの販売価格"), { target: { value: "20" } });
  fireEvent.change(screen.getByLabelText("出品する数"), { target: { value: "4" } });
  expect(button("出品する").disabled).toBe(true);
  fireEvent.change(screen.getByLabelText("出品する数"), { target: { value: "2" } });
  fireEvent.click(button("合計40シードで出品する"));

  expect(await screen.findByText("出品を受け付けました")).toBeTruthy();
  expect(body).toEqual({ item: "wheat_seed", unitPrice: 20, quantity: 2 });
});

test("販売中の出品だけを取り下げられる", async () => {
  const sold = Array.from({ length: 6 }, (_, i) => ({ ...listing, id: `sold${i}`, status: "sold_out", remaining: 0, mine: true }));
  routes["GET /api/market/v1/listings/mine"] = () => ({ body: { listings: [...sold, { ...listing, mine: true }] } });
  routes["POST /api/market/v1/listings/l/withdrawal"] = () => ({ status: 202, body: { ...listing, status: "withdrawing" } });
  await openTown("市場");

  // 終わった出品が多くても、販売中の出品は必ず見える
  fireEvent.click(await screen.findByRole("button", { name: "取り下げる" }));

  expect(await screen.findByText("取り下げを受け付けました")).toBeTruthy();
  expect(screen.getAllByText("完売")).toHaveLength(4);
  fireEvent.click(button("ほかの2件も表示"));
  expect(screen.getAllByText("完売")).toHaveLength(6);
});

test("取り消された注文の理由と市場価格を表示する", async () => {
  routes["GET /api/market/v1/orders"] = () => ({ body: { orders: [{ ...order, status: "cancelled", cancelReason: "insufficient_funds" }] } });
  routes["GET /api/market/v1/market-prices"] = () => ({ body: { marketPrices: [{ item: "wheat", lastPrice: 30, averagePrice: null, volume: 0 }] } });
  await openTown("市場");

  expect(await screen.findByText("残高が足りず、取り消しました")).toBeTruthy();
  expect(screen.getByRole("row", { name: "小麦 30 なし 0" })).toBeTruthy();
});

test("取引履歴の続きを読み込む", async () => {
  const at = "2026-12-27T00:00:00Z";
  routes["GET /api/wallet/v1/account/transactions"] = () => ({
    body: { transactions: [{ id: 9, amount: -500, reason: "parcel_purchase", occurredAt: at }], nextBefore: 9 },
  });
  routes["GET /api/wallet/v1/account/transactions?before=9"] = () => ({
    body: { transactions: [{ id: 1, amount: 1000, reason: "starter_funds", occurredAt: at }], nextBefore: null },
  });
  await openTown("取引履歴");

  fireEvent.click(await screen.findByRole("button", { name: "さらに表示" }));

  expect(await screen.findByText("+1,000シード")).toBeTruthy();
  expect(screen.getByText("-500シード")).toBeTruthy();
  expect(screen.queryByRole("button", { name: "さらに表示" })).toBeNull();
});

test("使える店舗だけを、場所と売れた数とともに地図へ渡す", async () => {
  const shop = { price: 200, cancelReason: null };
  const display = { id: "d", shelf: 1, item: "bread", unitPrice: 40, quantity: 12, remaining: 7, status: "open", rejectReason: null };
  routes["GET /api/land/v1/parcels"] = () => ({
    body: { parcels: [{ ...land, id: "a", x: 9, ownership: "mine", use: "business" }, { ...land, id: "b", x: 10, ownership: "mine", use: "business" }] },
  });
  routes["GET /api/shop/v1/shops"] = () => ({
    body: {
      gameTime: { seconds: 0, rate: 24 }, price: 200, shelves: 3, salesTaxPercent: 10,
      shops: [{ ...shop, id: "open", parcelId: "a", status: "ready", displays: [display] }, { ...shop, id: "waiting", parcelId: "b", status: "pending", displays: [] }],
    },
  });
  await openTown();

  expect(JSON.parse(document.querySelector("output")!.textContent!)).toEqual([{ id: "open", x: 9, y: 0, sold: { d: 5 } }]);
});

test("ほかのプレイヤーの区画を、畑と設備の様子どおりに地図と文で示す", async () => {
  const other = { ...land, ownership: "other", use: "farmland" };
  const shops = { stocked: true, visits: 3 };
  routes["GET /api/land/v1/parcels"] = () => ({
    body: {
      parcels: [
        { ...land, id: "mine", ownership: "mine", use: "farmland" },
        { ...other, id: "bare" }, { ...other, id: "soil" }, { ...other, id: "young" }, { ...other, id: "ripe" },
        { ...other, id: "empty", use: "business" }, { ...other, id: "busy", x: 9, y: 4, use: "business" },
        { ...other, id: "lot", use: "residential" }, { ...other, id: "frame", use: "residential" }, { ...other, id: "home", use: "residential" },
      ],
    },
  });
  routes["GET /api/farm/v1/fields"] = () => ({
    body: { gameTime: { seconds: 86400, rate: 24 }, fields: [{ id: "field", parcelId: "mine", planting: null }] },
  });
  routes["GET /api/town/v1/scenery"] = () => ({
    body: {
      landscape: { stage: 2, nextAt: 150 },
      fields: [
        { parcelId: "mine", crop: "tomato", startedAt: 0, maturesAt: 1 }, // 遅れて届く自分の様子は使わない
        { parcelId: "soil", crop: null, startedAt: null, maturesAt: null },
        { parcelId: "young", crop: "carrot", startedAt: 86400, maturesAt: 3 * 86400 },
        { parcelId: "ripe", crop: "wheat", startedAt: 0, maturesAt: 86400 },
      ],
      workshops: [{ parcelId: "busy", working: true }],
      shops: [{ parcelId: "busy", ...shops }],
      houses: [{ parcelId: "frame", completed: false }, { parcelId: "home", completed: true }],
    },
  });
  await openTown();

  expect(button("地図 mine soil")).toBeTruthy();
  for (const [tile, ...notes] of [
    ["bare owned", "ほかのプレイヤーの農地です", "まだ畑はありません"],
    ["soil soil", "畑には何も植わっていません"],
    ["young sprout carrot", "ニンジンが育っています"],
    ["ripe mature wheat", "小麦が実っています"],
    ["empty business", "ほかのプレイヤーの商工業地です", "まだ何もありません"],
    ["busy business working stocked", "加工場で製造しています", "店舗に商品が並んでいます"],
    ["lot residential", "ほかのプレイヤーの住宅地です", "まだ何もありません"],
    ["frame residential building", "住宅を建てています"],
    ["home residential completed", "住宅が建っています"],
  ]) {
    fireEvent.click(button(`地図 ${tile} 他`));
    for (const note of notes) expect(screen.getByText(note)).toBeTruthy();
  }
  expect(JSON.parse(document.querySelector("output")!.textContent!)).toEqual([{ id: "busy", x: 9, y: 4, sold: { visits: 3 } }]);
});

test("Townに接続できなくても、農園は操作でき、ほかの区画は用途だけで描く", async () => {
  routes["GET /api/land/v1/parcels"] = () => ({
    body: { parcels: [{ ...land, id: "parcel", ownership: "mine", use: "farmland" }, { ...land, id: "next", ownership: "other", use: "business" }] },
  });
  routes["GET /api/town/v1/scenery"] = () => ({ status: 503, body: null });
  await openTown();

  expect(button("小麦を植える").disabled).toBe(false);
  fireEvent.click(button("地図 next business 他"));
  expect(screen.getByText("今の様子を取得できません")).toBeTruthy();
});

test("人口、満足度、住民が欲しい物を示す", async () => {
  await openTown("街");
  expect(screen.getByText("人口 20人")).toBeTruthy();
  expect(screen.getByText("20人（上限25人）")).toBeTruthy();
  expect(screen.getByText("まだ買い物の記録がありません")).toBeTruthy();
  expect(screen.getByText("土の小道")).toBeTruthy();
  expect(screen.getByText("人口が50人になると「石畳の道」に変わります")).toBeTruthy();
  expect(screen.getByText("パン").parentElement!.textContent).toBe("パン4個");

  cleanup();
  routes["GET /api/population/v1/population"] = () => ({ body: { population: 1050, limit: 1200, satisfaction: 72, demands: [] } });
  routes["GET /api/town/v1/scenery"] = () => ({ body: { landscape: { stage: 4, nextAt: null }, fields: [], workshops: [], shops: [] } });
  await openTown("街");
  expect(screen.getByText("ベンチと噴水のある道")).toBeTruthy();
  expect(screen.getByText("1,050人（上限1,200人）")).toBeTruthy();
  expect(screen.getByText("72%")).toBeTruthy();
});

test("Townに接続できない間は、景観の案内だけを隠す", async () => {
  routes["GET /api/town/v1/scenery"] = () => ({ status: 503, body: null });
  await openTown("街");
  expect(screen.getByText("20人（上限25人）")).toBeTruthy();
  expect(screen.queryByText("街の景観")).toBeNull();
});

test("Populationに接続できなくても、農園は操作できる", async () => {
  routes["GET /api/population/v1/population"] = () => ({ status: 503, body: null });
  await openTown();
  expect(button("小麦を植える").disabled).toBe(false);
  fireEvent.click(button("街"));
  expect(screen.getByText("人口の情報を取得できません")).toBeTruthy();
});
