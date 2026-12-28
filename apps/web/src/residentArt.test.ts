import { expect, test } from "vitest";
import { lookCount, paintResident, RESIDENT_H, RESIDENT_W } from "./residentArt";

test("住民の絵は、姿と動きごとに異なり、枠からはみ出さない", () => {
  const arts = new Set<string>();
  for (let look = 0; look < lookCount; look++) {
    for (const back of [false, true]) {
      for (const bag of [false, true]) {
        for (const frame of [0, 1, 2]) {
          const dots = new Map<string, unknown>();
          const canvas = {
            fillStyle: "" as unknown,
            fillRect(x: number, y: number, w: number, h: number) {
              for (const value of [x, y, w, h]) expect(Number.isInteger(value)).toBe(true);
              expect(x >= 0 && y >= 0 && x + w <= RESIDENT_W && y + h <= RESIDENT_H, `${x},${y},${w},${h}`).toBe(true);
              for (let i = 0; i < w; i++) for (let j = 0; j < h; j++) dots.set(`${x + i},${y + j}`, this.fillStyle);
            },
          };
          paintResident(canvas, { look, back, bag, frame });
          arts.add(JSON.stringify([...dots].sort(([a], [b]) => (a < b ? -1 : 1))));
        }
      }
    }
  }
  expect(arts.size).toBe(lookCount * 12);
});
