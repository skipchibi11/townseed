import * as Phaser from "phaser";
import type { Stage } from "./api";
import type { TileLook } from "./game";
import type { Tile } from "./TownMap";
import { lookCount, paintResident, type Pose, RESIDENT_H, RESIDENT_W } from "./residentArt";
import { type MapShop, type Resident, Residents } from "./residents";
import { INITIAL_ROWS, type Point, Streets, toView } from "./streets";
import {
  ART_H, type Dots, flowersOnly, fountainFrames, hasBench, hasFountain, hasLamp, houseColors, paintArrow, paintBench, paintBusiness, paintFountain, paintGround, paintLamp, paintMarker, paintRail, paintResidential, paintRoad, paintSaleSign, paintTile,
  TILE_H, TILE_TOP, TILE_W, tileVariant,
} from "./tileArt";

// ドットの大きさをそろえるため、等倍以上は整数倍だけにする。0.5は狭い画面で街全体を見るため
const ZOOMS = [0.5, 1, 2, 3, 4, 6, 9];
const INITIAL_ZOOM = ZOOMS.indexOf(3);
const DRAG_THRESHOLD = 8;
const WHEEL_STEP = 80;
const GROUND = -1000; // 地面は、すべての物と人より先に描く
const MAX_STEP_MS = 100; // 画面を離れていた間の分を、まとめて動かさない
const unowned = new Set<TileLook>(["grass", "sale", "water"]); // 所有者のいないマス

export class TownScene extends Phaser.Scene {
  private sprites = new Map<string, Phaser.GameObjects.Image>();
  private streets = new Streets(INITIAL_ROWS);
  private residents = new Residents(this.streets, 0);
  private rows = INITIAL_ROWS;
  private walkers: Phaser.GameObjects.Image[] = [];
  private walked = 0;
  private stage: Stage | undefined;
  private roads: Phaser.GameObjects.Image[] = [];
  private fountains: Phaser.GameObjects.Image[] = [];
  private still = false;
  private marker!: Phaser.GameObjects.Container;
  private arrow!: Phaser.GameObjects.Container;
  private zoomIndex = INITIAL_ZOOM;
  private center = { x: 0, y: TILE_H * 8 };
  private area = new Phaser.Geom.Rectangle(0, TILE_H * 8, 0, 0);
  private selected: string | null = null;
  private pressed = false;
  private dragged = false;
  private wheel = 0;
  private readonly onSelect: (id: string) => void;
  private readonly onReady: (scene: TownScene) => void;

  constructor(onSelect: (id: string) => void, onReady: (scene: TownScene) => void) {
    super("town");
    this.onSelect = onSelect;
    this.onReady = onReady;
  }

  create() {
    const corners = this.add.image(0, 0, this.texture("marker", TILE_W, ART_H, paintMarker)).setOrigin(0.5, TILE_TOP / ART_H);
    const arrow = this.add.image(0, 0, this.texture("arrow", 10, 10, paintArrow));
    this.arrow = this.add.container(0, 0, arrow);
    this.marker = this.add.container(0, 0, [corners, this.arrow]).setDepth(10_000).setVisible(false);
    this.still = window.matchMedia("(prefers-reduced-motion: reduce)").matches;
    if (!this.still) {
      this.tweens.add({ targets: arrow, y: -4, duration: 500, ease: "Sine.easeInOut", yoyo: true, repeat: -1 });
    }

    this.drawRoads(1);

    this.input.on("pointerdown", () => {
      this.pressed = true;
      this.dragged = false;
    });
    // マスの選択の後に届く。押した記録を残すと、次に地図の外のボタンを押したとき、その下のマスを選んでしまう
    this.input.on("pointerup", () => {
      this.pressed = false;
    });
    this.input.on("pointermove", (pointer: Phaser.Input.Pointer) => this.drag(pointer));
    this.input.on("wheel", (pointer: Phaser.Input.Pointer, _over: unknown, _dx: number, dy: number) => {
      this.wheel += dy;
      if (Math.abs(this.wheel) < WHEEL_STEP) return;
      this.zoomBy(this.wheel < 0 ? 1 : -1, pointer);
      this.wheel = 0;
    });
    this.scale.on("resize", this.applyCamera, this);
    this.applyCamera();
    this.onReady(this);
  }

  update(_time: number, delta: number) {
    if (this.still) return;
    const elapsed = Math.min(delta, MAX_STEP_MS);
    this.walked += elapsed;
    this.residents.step(elapsed / 1000);
    this.drawResidents();
    const texture = this.fountainTexture(Math.floor(this.walked / 200) % fountainFrames);
    for (const fountain of this.fountains) fountain.setTexture(texture);
  }

  /** stageは道の景観の段階。取得できない間はundefinedで、前の景観のままにする。 */
  show(tiles: Tile[], selected: string | null, shops: MapShop[], walkers: number, stage: Stage | undefined) {
    this.fitStreets(tiles);
    if (stage) this.drawRoads(stage);
    this.residents.setShops(shops);
    this.residents.setCount(walkers);
    this.drawResidents();
    this.marker.setVisible(false);
    const owned = new Set(tiles.filter(({ look }) => !unowned.has(look)).map(({ x, y }) => `${x},${y}`));
    for (const tile of tiles) {
      const view = toView(tile.x, tile.y);
      const { x, y } = place(view);
      const texture = this.tileTexture(tile, owned);
      let sprite = this.sprites.get(tile.id);
      if (!sprite) {
        const water = tile.look === "water";
        this.addTile(view, this.texture(`ground-${water}`, TILE_W, ART_H, (dots) => paintGround(dots, water)), GROUND);
        sprite = this.addTile(view, texture);
        const middle = TILE_TOP + TILE_H / 2;
        const diamond = new Phaser.Geom.Polygon([TILE_W / 2, TILE_TOP, TILE_W, middle, TILE_W / 2, TILE_TOP + TILE_H, 0, middle]);
        sprite.setInteractive({ hitArea: diamond, hitAreaCallback: Phaser.Geom.Polygon.Contains, useHandCursor: true });
        sprite.on("pointerup", () => {
          if (this.pressed && !this.dragged) this.onSelect(tile.id);
        });
        this.sprites.set(tile.id, sprite);
        Phaser.Geom.Rectangle.MergeXY(this.area, x, y + TILE_H / 2);
      }
      sprite.setTexture(texture);
      if (tile.id === selected) {
        this.marker.setPosition(x, y).setVisible(true);
        const tall = tile.facilities?.workshop || tile.facilities?.shop || tile.house || (unowned.has(tile.look) && tile.look !== "water");
        this.arrow.setY(tall ? -TILE_TOP + 4 : -14);
      }
    }
    if (selected !== this.selected && this.marker.visible) this.reveal(this.selected === null);
    this.selected = selected;
  }

  /** 街が広がったら、道を延ばす。住民は、新しい道の上で歩き直す。 */
  private fitStreets(tiles: Tile[]) {
    const rows = tiles.reduce((max, { y }) => Math.max(max, y + 1), INITIAL_ROWS);
    if (rows === this.rows) return;
    this.rows = rows;
    this.streets = new Streets(rows);
    this.residents = new Residents(this.streets, 0);
    const { stage } = this;
    this.stage = undefined;
    if (stage) this.drawRoads(stage);
  }

  private addTile(view: Point, texture: string, depth = 0) {
    const { x, y } = place(view);
    return this.add.image(x, y, texture).setOrigin(0.5, TILE_TOP / ART_H).setDepth(depth + view.u + view.v);
  }

  private drawRoads(stage: Stage) {
    if (stage === this.stage) return;
    this.stage = stage;
    for (const image of this.roads.splice(0)) image.destroy();
    this.fountains = [];
    const add = (at: Point, texture: string, depth?: number) => {
      const image = this.addTile(at, texture, depth);
      this.roads.push(image);
      return image;
    };
    const art = (key: string, paint: (dots: Dots) => void) => this.texture(key, TILE_W, ART_H, paint);
    for (const { u, v, kind } of this.streets.tiles) {
      const at = { u, v };
      const variant = tileVariant(u, v);
      add(at, art(`road-${kind}-${variant}-${stage}`, (dots) => paintRoad(dots, kind, variant, stage)), GROUND);
      if (hasLamp(kind, stage)) add(at, art("lamp", paintLamp));
      if (hasFountain(kind, variant, stage)) this.fountains.push(add(at, this.fountainTexture(0)));
      if (kind !== "bridge" && kind !== "crossing" && hasBench(kind, variant, stage)) add(at, art(`bench-${kind}`, (dots) => paintBench(dots, kind)));
      if (kind !== "bridge") continue;
      add(at, art("rail-back", (dots) => paintRail(dots, "back")));
      add(at, art("rail-front", (dots) => paintRail(dots, "front")), 0.9);
    }
  }

  private fountainTexture(frame: number): string {
    return this.texture(`fountain-${frame}`, TILE_W, ART_H, (dots) => paintFountain(dots, frame));
  }

  private drawResidents() {
    const { all } = this.residents;
    for (const gone of this.walkers.splice(all.length)) gone.destroy();
    all.forEach((r, i) => {
      this.walkers[i] ??= this.add.image(0, 0, this.residentTexture(r, 0)).setOrigin(0.5, (RESIDENT_H - 1) / RESIDENT_H);
      const { x, y } = place(r.position);
      const frame = this.still ? 0 : 1 + (Math.floor(this.walked / 180 + i) % 2);
      // 同じマスの物より手前で、手前のマスの物より奥。同じマスでは、手前の人を後に描く
      const depth = Math.floor(r.position.u) + Math.floor(r.position.v) + 0.4 + ((r.position.u % 1) + (r.position.v % 1)) / 5;
      this.walkers[i]!
        .setTexture(this.residentTexture(r, frame))
        .setFlipX(r.heading.u - r.heading.v > 0)
        .setPosition(Math.round(x), Math.round(y))
        .setDepth(depth)
        .setVisible(!r.inside);
    });
  }

  private residentTexture({ id, heading, bag }: Resident, frame: number): string {
    const pose: Pose = { look: id % lookCount, back: heading.u + heading.v < 0, frame, bag };
    return this.texture(`resident-${Object.values(pose).join("-")}`, RESIDENT_W, RESIDENT_H, (dots) => paintResident(dots, pose));
  }

  /** 拡大率を1段階変える。focusがあれば、その位置を動かさずに拡大する。 */
  zoomBy(step: 1 | -1, focus?: { x: number; y: number }) {
    const before = ZOOMS[this.zoomIndex]!;
    this.zoomIndex = Phaser.Math.Clamp(this.zoomIndex + step, 0, ZOOMS.length - 1);
    const after = ZOOMS[this.zoomIndex]!;
    if (focus) {
      this.center.x += (focus.x - this.scale.width / 2) * (1 / before - 1 / after);
      this.center.y += (focus.y - this.scale.height / 2) * (1 / before - 1 / after);
    }
    this.applyCamera();
  }

  private drag(pointer: Phaser.Input.Pointer) {
    if (!pointer.isDown || !this.pressed) {
      this.pressed = false;
      return;
    }
    if (!this.dragged) {
      if (pointer.getDistance() < DRAG_THRESHOLD) return;
      this.dragged = true;
    }
    const zoom = ZOOMS[this.zoomIndex]!;
    this.center.x -= (pointer.x - pointer.prevPosition.x) / zoom;
    this.center.y -= (pointer.y - pointer.prevPosition.y) / zoom;
    this.applyCamera();
  }

  /** 選択中のマスを画面の中央に置く。すでに見えていれば動かさない。 */
  private reveal(always: boolean) {
    const { x } = this.marker;
    const y = this.marker.y + TILE_H / 2;
    const zoom = ZOOMS[this.zoomIndex]!;
    const visible =
      Math.abs(x - this.center.x) * zoom < this.scale.width / 2 && Math.abs(y - this.center.y) * zoom < this.scale.height / 2;
    if (visible && !always) return;
    this.center = { x, y };
    this.applyCamera();
  }

  private applyCamera() {
    this.center.x = Phaser.Math.Clamp(this.center.x, this.area.left, this.area.right);
    this.center.y = Phaser.Math.Clamp(this.center.y, this.area.top, this.area.bottom);
    this.cameras.main.setZoom(ZOOMS[this.zoomIndex]!).centerOn(this.center.x, this.center.y);
  }

  private tileTexture({ x, y, look, mine = false, offered = false, crop, facilities, house }: Tile, owned: Set<string>): string {
    let variant = tileVariant(x, y);
    // 畑や設備が木に隠れないようにする
    if ((look === "grass" || look === "sale") && [-1, 0, 1].some((dx) => [-1, 0, 1].some((dy) => owned.has(`${x + dx},${y + dy}`)))) {
      variant = flowersOnly(variant);
    }
    if (look === "business") {
      const { workshop, shop } = facilities ?? {};
      return this.texture(`business-${workshop ?? ""}-${shop ?? ""}-${mine}-${offered}`, TILE_W, ART_H, (dots) => {
        paintBusiness(dots, { workshop, shop }, mine);
        if (offered) paintSaleSign(dots);
      });
    }
    if (look === "residential") {
      const color = variant % houseColors;
      return this.texture(`residential-${house ?? ""}-${color}-${mine}-${offered}`, TILE_W, ART_H, (dots) => {
        paintResidential(dots, house, color, mine);
        if (offered) paintSaleSign(dots);
      });
    }
    return this.texture(`${look}-${crop ?? ""}-${variant}-${mine}-${offered}`, TILE_W, ART_H, (dots) => {
      paintTile(dots, look, crop, variant, mine);
      if (offered) paintSaleSign(dots);
    });
  }

  private texture(key: string, width: number, height: number, paint: (dots: Dots) => void): string {
    if (this.textures.exists(key)) return key;
    const canvas = this.textures.createCanvas(key, width, height);
    if (!canvas) throw new Error(`テクスチャを作れません: ${key}`);
    paint(canvas.context);
    canvas.refresh();
    return key;
  }
}

/** 表示上のマスの位置を、画面の座標に変える。 */
function place({ u, v }: Point) {
  return { x: (u - v) * (TILE_W / 2), y: (u + v) * (TILE_H / 2) };
}

/** 地図を表示し、片付ける関数を返す。 */
export function startTown(parent: HTMLElement, onSelect: (id: string) => void, onReady: (scene: TownScene) => void): () => void {
  const game = new Phaser.Game({
    type: Phaser.AUTO,
    parent,
    pixelArt: true,
    backgroundColor: "#cfeef5",
    scale: { mode: Phaser.Scale.RESIZE },
    audio: { noAudio: true },
    banner: false,
    scene: new TownScene(onSelect, onReady),
  });
  return () => game.destroy(true);
}
