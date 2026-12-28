import { length, type Point, type Streets } from "./streets";

// 道を歩く住民。見た目だけで、サーバーの状態には影響しない。

/** 地図に描く店舗。soldは、陳列ごとの売れた数。 */
export type MapShop = { id: string; x: number; y: number; sold: Record<string, number> };

type Purpose = "stroll" | "look" | "buy";

export type Resident = {
  /** 0から始まる番号。服や髪の色を決める。 */
  id: number;
  position: Point;
  /** 進んでいる向き。 */
  heading: Point;
  bag: boolean;
  /** 店の中にいるか。 */
  inside: boolean;
  speed: number;
  /** すれ違えるよう、道の中央からずらす幅。 */
  lane: Point;
  path: { to: Point; corner?: number; door?: boolean }[];
  corner: number;
  cameFrom: number;
  purpose: Purpose;
  /** 次の角に着いたら買いに行く店舗。 */
  errand: string | null;
  /** 店から出るまで、または袋を片付けるまでの秒数。 */
  timer: number;
};

const MIN_WALKERS = 20;
const MAX_WALKERS = 40;
const LOOK_CHANCE = 0.15; // 角で、近くの店をのぞきに行く割合
const LOOK_DISTANCE = 10;
const STAY_SECONDS = 3;
const BAG_SECONDS = 40;
const MAX_BUYERS = 3; // 一度に多く売れても、店の前が混み合わないようにする

/** 地図に描く住民の数。人口がわからなければ、最も少ない人数にする。 */
export const walkerCount = (population = MIN_WALKERS) => Math.min(MAX_WALKERS, population);

/** 前回の取得から新しく売れた店舗を、描く買い物客の数だけ並べる。 */
export function newBuyers(before: MapShop[], after: MapShop[]): string[] {
  return after.flatMap((shop) => {
    const known = before.find((s) => s.id === shop.id);
    if (!known) return []; // 画面を開く前に売れた分
    const sold = Object.entries(shop.sold).reduce((sum, [display, n]) => sum + Math.max(0, n - (known.sold[display] ?? 0)), 0);
    return Array.from({ length: Math.min(sold, MAX_BUYERS) }, () => shop.id);
  });
}

export class Residents {
  readonly all: Resident[];
  private shops: MapShop[] = [];
  private buyers: string[] = [];
  private readonly streets: Streets;
  private readonly random: () => number;

  constructor(streets: Streets, count: number, random: () => number = Math.random) {
    this.streets = streets;
    this.random = random;
    this.all = [];
    this.setCount(count);
  }

  /** 歩く人数を変える。増えた人は、道の途中から歩き始める。 */
  setCount(count: number) {
    this.all.length = Math.min(this.all.length, count);
    while (this.all.length < count) this.all.push(this.arrive(this.all.length));
  }

  private arrive(id: number): Resident {
    const { random } = this;
    const corner = this.pick(this.streets.corners.map((_, i) => i));
    const next = this.pick(this.streets.neighbors(corner));
    const [from, to] = [this.streets.corners[corner]!, this.streets.corners[next]!];
    const lane = { u: (random() - 0.5) * 0.36, v: (random() - 0.5) * 0.36 };
    const at = random();
    return {
      id,
      position: { u: from.u + (to.u - from.u) * at + lane.u, v: from.v + (to.v - from.v) * at + lane.v },
      heading: { u: to.u - from.u, v: to.v - from.v },
      bag: false,
      inside: false,
      speed: 0.45 + random() * 0.25,
      lane,
      path: [this.toCorner(next, lane)],
      corner,
      cameFrom: corner,
      purpose: "stroll",
      errand: null,
      timer: 0,
    };
  }

  setShops(shops: MapShop[]) {
    this.buyers.push(...newBuyers(this.shops, shops));
    this.shops = shops;
  }

  /** seconds秒だけ進める。 */
  step(seconds: number) {
    this.buyers = this.buyers.filter((id) => !this.sendBuyer(id));
    for (const resident of this.all) this.move(resident, seconds);
  }

  /** 店に最も近い、手の空いた住民を買い物に行かせる。いなければfalseを返し、次の機会を待つ。 */
  private sendBuyer(id: string): boolean {
    const shop = this.shops.find((s) => s.id === id);
    if (!shop) return true; // なくなった店舗
    const front = this.streets.shopEntrance(shop.x, shop.y).steps[0]!;
    const free = this.all.filter((r) => r.purpose === "stroll" && !r.inside && !r.bag && r.errand === null && r.path.length <= 1);
    if (free.length === 0) return false;
    free.reduce((a, b) => (length(a.position, front) <= length(b.position, front) ? a : b)).errand = id;
    return true;
  }

  private move(r: Resident, seconds: number) {
    if (r.timer > 0 && (r.inside || r.bag)) {
      r.timer -= seconds;
      if (r.timer > 0 && r.inside) return;
      if (r.timer <= 0 && r.inside) {
        r.inside = false;
        r.bag ||= r.purpose === "buy";
        r.timer = r.bag ? BAG_SECONDS : 0;
        r.purpose = "stroll";
      } else if (r.timer <= 0) {
        r.bag = false;
      }
    }
    for (let left = r.speed * seconds; left > 0; ) {
      const next = r.path[0];
      if (!next) {
        this.plan(r);
        continue;
      }
      const distance = length(r.position, next.to);
      if (distance > left) {
        r.heading = { u: next.to.u - r.position.u, v: next.to.v - r.position.v };
        r.position = {
          u: r.position.u + (r.heading.u / distance) * left,
          v: r.position.v + (r.heading.v / distance) * left,
        };
        return;
      }
      left -= distance;
      r.position = next.to;
      r.path.shift();
      if (next.corner !== undefined) [r.cameFrom, r.corner] = [r.corner, next.corner];
      if (next.door) {
        r.inside = true;
        r.timer = STAY_SECONDS;
        return;
      }
    }
  }

  /** 角に着いた住民の、次の行き先を決める。 */
  private plan(r: Resident) {
    if (!r.bag) {
      const buying = this.shops.find((s) => s.id === r.errand);
      r.errand = null;
      if (buying) return this.visit(r, buying, "buy");
      const near = this.shops.filter((s) => length(this.streets.corners[r.corner]!, this.streets.shopEntrance(s.x, s.y).steps[0]!) < LOOK_DISTANCE);
      if (near.length > 0 && this.random() < LOOK_CHANCE) return this.visit(r, this.pick(near), "look");
    }
    const ways = this.streets.neighbors(r.corner).filter((c) => c !== r.cameFrom);
    r.path = [this.toCorner(ways.length > 0 ? this.pick(ways) : r.cameFrom, r.lane)];
  }

  private visit(r: Resident, shop: MapShop, purpose: Purpose) {
    const entrance = this.streets.shopEntrance(shop.x, shop.y);
    const [near, far] = entrance.corners
      .map((corner) => ({ corner, path: this.streets.route(r.corner, corner) }))
      .sort((a, b) => a.path.length - b.path.length) as [{ corner: number; path: number[] }, { corner: number }];
    const steps = entrance.steps.map((to, i) => ({ to, door: i === entrance.steps.length - 1 }));
    const back = entrance.steps.slice(0, -1).reverse().map((to) => ({ to }));
    r.purpose = purpose;
    r.path = [...near.path.map((c) => this.toCorner(c, r.lane)), ...steps, ...back, this.toCorner(far.corner, r.lane)];
  }

  private toCorner(corner: number, lane: Point) {
    const { u, v } = this.streets.corners[corner]!;
    return { to: { u: u + lane.u, v: v + lane.v }, corner };
  }

  private pick<T>(items: readonly T[]): T {
    return items[Math.floor(this.random() * items.length)]!;
  }
}
