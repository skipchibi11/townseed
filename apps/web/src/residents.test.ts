import { expect, test } from "vitest";
import { type MapShop, newBuyers, Residents, walkerCount } from "./residents";
import { INITIAL_ROWS, Streets, toView } from "./streets";

/** 毎回同じ並びになる乱数。 */
function seeded(seed: number) {
  return () => (seed = (seed * 16807) % 2147483647) / 2147483647;
}

const shop = (sold: Record<string, number>, x = 9): MapShop => ({ id: `shop-${x}`, x, y: 5, sold });
const streets = new Streets(INITIAL_ROWS);
const roads = new Set(streets.tiles.map(({ u, v }) => `${u},${v}`));
const cell = ({ position }: { position: { u: number; v: number } }) => `${Math.floor(position.u)},${Math.floor(position.v)}`;

test("新しく売れた店舗だけに、買い物客を3人まで向かわせる", () => {
  expect(newBuyers([], [shop({ d: 5 })])).toEqual([]); // 画面を開く前に売れた分
  expect(newBuyers([shop({ d: 5 })], [shop({ d: 5 })])).toEqual([]);
  expect(newBuyers([shop({ d: 5 })], [shop({ d: 6, e: 1 })])).toEqual(["shop-9", "shop-9"]);
  expect(newBuyers([shop({ d: 5 })], [shop({ d: 10 })])).toHaveLength(3);
  expect(newBuyers([shop({ d: 5 })], [shop({ e: 0 })])).toEqual([]); // 棚を並べ替えた
});

test("住民は道から外れず、とどまらずに歩く", () => {
  const residents = new Residents(streets, 40, seeded(1));
  const visited = residents.all.map(() => new Set<string>());
  for (let i = 0; i < 1200; i++) {
    residents.step(0.1);
    residents.all.forEach((r, n) => {
      expect(roads.has(cell(r)), cell(r)).toBe(true);
      visited[n]!.add(cell(r));
    });
  }
  for (const cells of visited) expect(cells.size).toBeGreaterThan(20);
  expect(residents.all.some((r) => r.bag || r.inside)).toBe(false);
});

for (const x of [9, 10]) {
  test(`売れると店に入り、袋を持って出てくる（x=${x}）`, () => {
    const residents = new Residents(streets, 20, seeded(2));
    residents.setShops([shop({ d: 0 }, x)]);
    residents.setShops([shop({ d: 2 }, x)]);
    const home = Object.values(toView(x, 5)).join();
    const buyers = new Set<number>();
    for (let i = 0; i < 600; i++) {
      residents.step(0.1);
      for (const r of residents.all) {
        expect(roads.has(cell(r)) || cell(r) === home, cell(r)).toBe(true);
        if (r.bag) buyers.add(r.id);
      }
    }
    expect(buyers.size).toBe(2);
    for (let i = 0; i < 600; i++) residents.step(0.1);
    expect(residents.all.some((r) => r.bag)).toBe(false); // しばらくすると袋を片付ける
  });
}

test("売れていなければ、店をのぞいても袋を持たない", () => {
  const residents = new Residents(streets, 20, seeded(3));
  residents.setShops([shop({ d: 4 })]);
  let entered = 0;
  for (let i = 0; i < 1200; i++) {
    residents.step(0.1);
    entered += residents.all.filter((r) => r.inside).length;
    expect(residents.all.some((r) => r.bag)).toBe(false);
  }
  expect(entered).toBeGreaterThan(0);
});

test("買い物客が向かう途中で店舗がなくなっても、歩き続ける", () => {
  const residents = new Residents(streets, 5, seeded(4));
  residents.setShops([shop({ d: 0 })]);
  residents.setShops([shop({ d: 3 })]);
  residents.step(0.1);
  residents.setShops([]);
  for (let i = 0; i < 1200; i++) residents.step(0.1);
  expect(residents.all.every((r) => !r.inside && r.errand === null)).toBe(true);
});

test("人口に合わせて、歩く住民を40人まで増減する", () => {
  expect([undefined, 20, 33, 500].map(walkerCount)).toEqual([20, 20, 33, 40]);
  const residents = new Residents(streets, 20, seeded(5));
  const first = [...residents.all];
  residents.setCount(33);
  expect(residents.all.slice(0, 20)).toEqual(first); // 歩いている人はそのまま
  expect(residents.all.map((r) => r.id)).toEqual(Array.from({ length: 33 }, (_, i) => i));
  for (const r of residents.all) expect(roads.has(cell(r))).toBe(true);
  residents.setCount(21);
  residents.step(0.1);
  expect(residents.all).toHaveLength(21);
});
