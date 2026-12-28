import { expect, test } from "vitest";
import type { CropId, Stage } from "./api";
import { cropNames, type Facilities, type HouseLook } from "./game";
import {
  ART_H, type Dots, fountainFrames, hasBench, hasFountain, hasLamp, houseColors, paintBench, paintBusiness, paintFountain, paintGround, paintLamp, paintRail, paintResidential, paintRoad, paintSaleSign, paintTile, TILE_W, tileVariant,
} from "./tileArt";
import { INITIAL_ROWS, Streets } from "./streets";

type Look = Parameters<typeof paintTile>[1];

function record(name: string, draw: (dots: Dots) => void): string {
  const dots = new Map<string, unknown>();
  const canvas = {
    fillStyle: "" as unknown,
    fillRect(x: number, y: number, w: number, h: number) {
      // 描く回数が多く、毎回expectを呼ぶとCIで時間切れになるため、違反したときだけ失敗させる
      const inside = x >= 0 && y >= 0 && x + w <= TILE_W && y + h <= ART_H;
      if (!inside || ![x, y, w, h].every(Number.isInteger)) expect.fail(`${name}: ${x},${y},${w},${h}`);
      for (let i = 0; i < w; i++) for (let j = 0; j < h; j++) dots.set(`${x + i},${y + j}`, this.fillStyle);
    },
  };
  draw(canvas);
  return JSON.stringify([...dots].sort(([a], [b]) => (a < b ? -1 : 1)));
}

const paint = (look: Look, crop?: CropId, variant = 0) =>
  record(`${look} ${crop} ${variant}`, (dots) => paintTile(dots, look, crop, variant));

const crops = Object.keys(cropNames) as CropId[];

test("作物ごとに、成長の段階と収穫時の絵が異なる", () => {
  const arts = crops.flatMap((crop) => [paint("growing", crop), paint("mature", crop)]);
  expect(new Set([...arts, paint("soil"), paint("sprout", "carrot")]).size).toBe(crops.length * 2 + 2);
});

test("どの絵も枠からはみ出さない", () => {
  for (const look of ["grass", "sale", "water", "owned"] as const) {
    for (let variant = 0; variant < 16; variant++) paint(look, undefined, variant);
  }
});

test("自分の区画だけに、枠からはみ出さない柵を描く", () => {
  for (const look of ["owned", "soil", "mature"] as const) {
    const mine = record(`${look} mine`, (dots) => paintTile(dots, look, "carrot", 0, true));
    expect(mine).not.toBe(paint(look, "carrot"));
  }
  const business = (mine: boolean) => record(`business ${mine}`, (dots) => paintBusiness(dots, { workshop: "idle" }, mine));
  expect(business(true)).not.toBe(business(false));
});

test("商工業地は、設備の組み合わせと状態ごとに絵が異なり、枠からはみ出さない", () => {
  const arts = ([undefined, "idle", "working"] as Facilities["workshop"][]).flatMap((workshop) =>
    ([undefined, "empty", "stocked"] as Facilities["shop"][]).map((shop) =>
      record(`business ${workshop} ${shop}`, (dots) => paintBusiness(dots, { workshop, shop })),
    ),
  );
  expect(new Set([...arts, paint("owned")]).size).toBe(10);
});

test("住宅地は、空き地、建築中、完成した家の色ごとに絵が異なり、枠からはみ出さない", () => {
  const draw = (house: HouseLook | undefined, color = 0, mine = false) =>
    record(`residential ${house} ${color}`, (dots) => paintResidential(dots, house, color, mine));
  const completed = Array.from({ length: houseColors }, (_, color) => draw("completed", color));
  expect(new Set([draw(undefined), draw("building"), ...completed, paint("owned")]).size).toBe(houseColors + 3);
  for (const house of [undefined, "building", "completed"] as const) expect(draw(house, 0, true)).not.toBe(draw(house));
});

const stages: Stage[] = [1, 2, 3, 4];

test("道、橋、道端の物の絵は、枠からはみ出さない", () => {
  for (const kind of ["column", "row", "crossing", "bridge"] as const) {
    for (const stage of stages) {
      for (let variant = 0; variant < 16; variant++) record(`${kind} ${variant} ${stage}`, (dots) => paintRoad(dots, kind, variant, stage));
    }
  }
  record("grass", (dots) => paintGround(dots, false));
  record("water", (dots) => paintGround(dots, true));
  record("lamp", paintLamp);
  record("sale sign", paintSaleSign);
  record("back", (dots) => paintRail(dots, "back"));
  record("front", (dots) => paintRail(dots, "front"));
  for (const kind of ["column", "row"] as const) record(`bench ${kind}`, (dots) => paintBench(dots, kind));
  const fountains = Array.from({ length: fountainFrames }, (_, i) => record(`fountain ${i}`, (dots) => paintFountain(dots, i)));
  expect(new Set(fountains).size).toBe(fountainFrames);
});

test("景観は4段階で変わり、街灯は3段階目、ベンチと噴水は4段階目から置く", () => {
  const seen = stages.map((stage) => {
    const roads = new Streets(INITIAL_ROWS).tiles.map(({ u, v, kind }) => ({ kind, variant: tileVariant(u, v) }));
    const count = (has: (road: (typeof roads)[number]) => boolean) => roads.filter(has).length > 0;
    return {
      art: record(`${stage}`, (dots) => paintRoad(dots, "column", 0, stage)),
      lamp: count((r) => hasLamp(r.kind, stage)),
      bench: count((r) => hasBench(r.kind, r.variant, stage)),
      fountain: count((r) => hasFountain(r.kind, r.variant, stage)),
    };
  });
  expect(new Set(seen.slice(0, 3).map((s) => s.art)).size).toBe(3);
  expect(seen.map((s) => s.lamp)).toEqual([false, false, true, true]);
  expect(seen.map((s) => s.bench)).toEqual([false, false, false, true]);
  expect(seen.map((s) => s.fountain)).toEqual([false, false, false, true]);
});

test("絵の種類は座標だけで決まる", () => {
  for (let x = 0; x < 16; x++) {
    for (let y = 0; y < 16; y++) {
      const variant = tileVariant(x, y);
      expect(variant).toBe(tileVariant(x, y));
      expect(variant >= 0 && variant < 16).toBe(true);
    }
  }
});
