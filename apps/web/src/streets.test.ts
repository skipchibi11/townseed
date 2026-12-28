import { describe, expect, test } from "vitest";
import { Streets, toView } from "./streets";

const key = ({ u, v }: { u: number; v: number }) => `${u},${v}`;

// 最初の広さから、4回広がった後まで
describe.each([16, 24, 32, 40, 48])("区画が%i行の街", (rows) => {
  const parcels = Array.from({ length: 16 * rows }, (_, i) => ({ x: i % 16, y: Math.floor(i / 16) }));
  const streets = new Streets(rows);
  const { corners } = streets;
  const roads = new Set(streets.tiles.map(key));
  const crossRoads = rows / 4 - 1;

  test("区画と道は重ならず、すき間なく並ぶ", () => {
    const places = parcels.map(({ x, y }) => key(toView(x, y)));
    expect(new Set(places).size).toBe(16 * rows);
    expect(places.some((p) => roads.has(p))).toBe(false);
    expect(places.length + roads.size).toBe(24 * (rows + crossRoads));
  });

  test("川を除くすべての区画が道に面し、川にはどの横の道にも橋が架かる", () => {
    for (const { x, y } of parcels) {
      if (x === 8) continue;
      const { u, v } = toView(x, y);
      expect(roads.has(key({ u: u - 1, v })) || roads.has(key({ u: u + 1, v })), `${x},${y}`).toBe(true);
    }
    expect(streets.tiles.filter((t) => t.kind === "bridge")).toHaveLength(crossRoads);
  });

  test("どの角からどの角へも、道の上だけを通って行ける", () => {
    for (let to = 0; to < corners.length; to++) {
      let from = 0;
      for (const next of streets.route(0, to)) {
        expect(streets.neighbors(from)).toContain(next);
        from = next;
      }
      expect(from).toBe(to);
    }
    for (let i = 0; i < corners.length; i++) {
      for (const j of streets.neighbors(i)) {
        const [a, b] = [corners[i]!, corners[j]!];
        expect(a.u === b.u || a.v === b.v).toBe(true);
        const steps = Math.abs(a.u - b.u) + Math.abs(a.v - b.v);
        for (let k = 0; k <= steps; k++) {
          const at = { u: Math.floor(a.u + ((b.u - a.u) * k) / steps), v: Math.floor(a.v + ((b.v - a.v) * k) / steps) };
          expect(roads.has(key(at)), key(at)).toBe(true);
        }
      }
    }
  });

  test("店舗へは面した道から入り、扉は自分の区画の中にある", () => {
    for (const { x, y } of parcels) {
      if (x === 8) continue;
      const { corners: ends, steps } = streets.shopEntrance(x, y);
      const home = toView(x, y);
      const [first, last] = [steps[0]!, steps.at(-1)!];
      expect(roads.has(key({ u: Math.floor(first.u), v: Math.floor(first.v) }))).toBe(true);
      expect({ u: Math.floor(last.u), v: Math.floor(last.v) }).toEqual(home);
      for (const step of steps.slice(1)) expect({ u: Math.floor(step.u), v: Math.floor(step.v) }).toEqual(home);
      expect(ends.map((i) => corners[i]!.u)).toEqual([first.u, first.u]);
      expect(streets.neighbors(ends[0])).toContain(ends[1]);
    }
  });
});
