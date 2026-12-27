import { expect, test } from "vitest";
import type { CropId } from "./api";
import { cropNames, type TileLook } from "./game";
import { ART_H, paintTile, TILE_W, tileVariant } from "./tileArt";

function paint(look: TileLook, crop?: CropId, variant = 0): string {
  const dots = new Map<string, unknown>();
  const canvas = {
    fillStyle: "" as unknown,
    fillRect(x: number, y: number, w: number, h: number) {
      for (const value of [x, y, w, h]) expect(Number.isInteger(value)).toBe(true);
      expect(x >= 0 && y >= 0 && x + w <= TILE_W && y + h <= ART_H, `${look} ${crop} ${variant}: ${x},${y},${w},${h}`).toBe(true);
      for (let i = 0; i < w; i++) for (let j = 0; j < h; j++) dots.set(`${x + i},${y + j}`, this.fillStyle);
    },
  };
  paintTile(canvas, look, crop, variant);
  return JSON.stringify([...dots].sort(([a], [b]) => (a < b ? -1 : 1)));
}

const crops = Object.keys(cropNames) as CropId[];

test("作物ごとに、成長の段階と収穫時の絵が異なる", () => {
  const arts = crops.flatMap((crop) => [paint("growing", crop), paint("mature", crop)]);
  expect(new Set([...arts, paint("soil"), paint("sprout", "carrot")]).size).toBe(crops.length * 2 + 2);
});

test("どの絵も枠からはみ出さない", () => {
  for (const look of ["grass", "sale", "water", "owned", "other"] as const) {
    for (let variant = 0; variant < 16; variant++) paint(look, undefined, variant);
  }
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
