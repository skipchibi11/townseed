import { expect, test } from "vitest";
import type { CropId } from "./api";
import { cropNames, type Facilities } from "./game";
import { ART_H, type Dots, paintBusiness, paintGround, paintLamp, paintRail, paintRoad, paintTile, TILE_W, tileVariant } from "./tileArt";

type Look = Parameters<typeof paintTile>[1];

function record(name: string, draw: (dots: Dots) => void): string {
  const dots = new Map<string, unknown>();
  const canvas = {
    fillStyle: "" as unknown,
    fillRect(x: number, y: number, w: number, h: number) {
      for (const value of [x, y, w, h]) expect(Number.isInteger(value)).toBe(true);
      expect(x >= 0 && y >= 0 && x + w <= TILE_W && y + h <= ART_H, `${name}: ${x},${y},${w},${h}`).toBe(true);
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

test("道、橋、街灯の絵は、枠からはみ出さない", () => {
  for (const kind of ["column", "row", "crossing", "bridge"] as const) {
    for (let variant = 0; variant < 16; variant++) record(`${kind} ${variant}`, (dots) => paintRoad(dots, kind, variant));
  }
  record("grass", (dots) => paintGround(dots, false));
  record("water", (dots) => paintGround(dots, true));
  record("lamp", paintLamp);
  record("back", (dots) => paintRail(dots, "back"));
  record("front", (dots) => paintRail(dots, "front"));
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
