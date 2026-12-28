// 道の配置と経路。区画の座標は変えず、表示の位置だけを道の分ずらす。Phaserには依存しない。

/** 表示上の位置。整数部がマス、小数部がマスの中の場所を表す。uは右下、vは左下へ進む。 */
export type Point = { u: number; v: number };

/** 街が広がる前の、区画の行の数。 */
export const INITIAL_ROWS = 16;
const COLUMNS = 16; // 区画の列の数。街は下へだけ広がる
const RIVER_X = 8;
const ROADS_BEFORE_X = [1, 3, 5, 7, 9, 11, 13, 15]; // どの区画も、左右のどちらかで道に面する
const ROAD_EVERY_Y = 4; // 横の道は、4行ごとに通る

const shiftX = (x: number) => x + ROADS_BEFORE_X.filter((r) => r <= x).length;
const shiftY = (y: number) => y + Math.floor(y / ROAD_EVERY_Y);

/** 区画の座標を、道を差し込んだ表示上のマスに変える。 */
export function toView(x: number, y: number): Point {
  return { u: shiftX(x), v: shiftY(y) };
}

const columns = ROADS_BEFORE_X.map((x) => shiftX(x) - 1);
const width = COLUMNS + columns.length;

export type RoadTile = { u: number; v: number; kind: "column" | "row" | "crossing" | "bridge" };

/** 店舗への入り方。cornersは店の前の道の両端、stepsは道から扉の前までの足取り。 */
export type Entrance = { corners: [number, number]; steps: Point[] };

export const length = (a: Point, b: Point) => Math.hypot(a.u - b.u, a.v - b.v);

/** 街の広さに合わせた道。街が広がったら作り直す。 */
export class Streets {
  readonly tiles: RoadTile[] = [];
  /** 道の角と端。住民はここで行き先を選ぶ。 */
  readonly corners: Point[] = [];
  private readonly links: number[][] = [];

  /** rowsは、区画の行の数。 */
  constructor(rows: number) {
    const roads = Array.from({ length: Math.ceil(rows / ROAD_EVERY_Y) - 1 }, (_, i) => shiftY((i + 1) * ROAD_EVERY_Y) - 1);
    const height = rows + roads.length;
    for (let u = 0; u < width; u++) {
      for (let v = 0; v < height; v++) {
        const column = columns.includes(u);
        const row = roads.includes(v);
        if (!column && !row) continue;
        const bridge = u === shiftX(RIVER_X);
        this.tiles.push({ u, v, kind: bridge ? "bridge" : column && row ? "crossing" : column ? "column" : "row" });
      }
    }

    const at = new Map<string, number>();
    const corner = (u: number, v: number) => {
      const key = `${u},${v}`;
      if (!at.has(key)) {
        at.set(key, this.corners.push({ u: u + 0.5, v: v + 0.5 }) - 1);
        this.links.push([]);
      }
      return at.get(key)!;
    };
    const connect = (line: number[]) => {
      for (let i = 1; i < line.length; i++) {
        this.links[line[i - 1]!]!.push(line[i]!);
        this.links[line[i]!]!.push(line[i - 1]!);
      }
    };
    for (const u of columns) connect([0, ...roads, height - 1].map((v) => corner(u, v)));
    for (const v of roads) connect([0, ...columns, width - 1].map((u) => corner(u, v)));
  }

  neighbors(corner: number): readonly number[] {
    return this.links[corner]!;
  }

  /** fromからtoまで、角をたどる最短の道順。fromを含まない。 */
  route(from: number, to: number): number[] {
    const { corners } = this;
    const distance = corners.map(() => Infinity);
    const previous = corners.map(() => -1);
    const open = new Set([from]);
    distance[from] = 0;
    while (open.size > 0) {
      const current = [...open].reduce((a, b) => (distance[a]! <= distance[b]! ? a : b));
      if (current === to) break;
      open.delete(current);
      for (const next of this.neighbors(current)) {
        const total = distance[current]! + length(corners[current]!, corners[next]!);
        if (total < distance[next]!) {
          distance[next] = total;
          previous[next] = current;
          open.add(next);
        }
      }
    }
    const path: number[] = [];
    for (let corner = to; corner !== from; corner = previous[corner]!) path.unshift(corner);
    return path;
  }

  /** 区画(x, y)の右半分に建つ店舗の、扉までの道順。 */
  shopEntrance(x: number, y: number): Entrance {
    const { corners } = this;
    const { u, v } = toView(x, y);
    const door = { u: u + 0.99, v: v + 0.3 };
    const right = columns.includes(u + 1);
    const road = right ? u + 1 : u - 1;
    // 扉は右側にある。左の道からは、敷地の手前を回り込む
    const steps = right
      ? [{ u: road + 0.5, v: door.v }, door]
      : [{ u: road + 0.5, v: v + 0.97 }, { u: door.u, v: v + 0.97 }, door];
    const ends = corners.flatMap((c, i) => (c.u === road + 0.5 ? [i] : []));
    // 地図の端では、扉の前が最初の角や最後の角より外側になる
    const passed = ends.filter((i) => corners[i]!.v <= steps[0]!.v).length;
    const last = Math.min(Math.max(passed, 1), ends.length - 1);
    return { corners: [ends[last - 1]!, ends[last]!], steps };
  }
}
