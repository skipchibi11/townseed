import * as Phaser from "phaser";
import type { CropId } from "./api";
import type { TileLook } from "./game";
import type { Tile } from "./TownMap";

const HALF_W = 16;
const HALF_H = 8;
const TEXTURE_H = 32; // 上半分は作物を描くための余白

const ground: Record<TileLook, number> = {
  grass: 0x7fb35a,
  water: 0x4a90c2,
  owned: 0xb9d67a,
  other: 0x9a9f6b,
  soil: 0x8a5a3a,
  sprout: 0x8a5a3a,
  growing: 0x8a5a3a,
  mature: 0x8a5a3a,
};

const cropColors: Record<CropId, number> = {
  carrot: 0xf08a32,
  potato: 0xd9b36a,
  tomato: 0xe0452f,
  wheat: 0xf2d04e,
  strawberry: 0xe83a5f,
};

export class TownScene extends Phaser.Scene {
  private sprites = new Map<string, Phaser.GameObjects.Image>();
  private marker!: Phaser.GameObjects.Image;
  private readonly onSelect: (id: string) => void;
  private readonly onReady: (scene: TownScene) => void;

  constructor(onSelect: (id: string) => void, onReady: (scene: TownScene) => void) {
    super("town");
    this.onSelect = onSelect;
    this.onReady = onReady;
  }

  create() {
    this.marker = this.add.image(0, 0, this.markerTexture()).setDepth(10_000).setVisible(false);
    const fit = () => {
      const { width, height } = this.scale;
      // 16×16の街全体が収まる倍率にする
      this.cameras.main.setZoom(Math.max(0.5, Math.min(width / (HALF_W * 34), height / (HALF_H * 36))));
      this.cameras.main.centerOn(0, HALF_H * 15);
    };
    fit();
    this.scale.on("resize", fit);
    this.onReady(this);
  }

  show(tiles: Tile[], selected: string | null) {
    this.marker.setVisible(false);
    for (const tile of tiles) {
      const x = (tile.x - tile.y) * HALF_W;
      const y = (tile.x + tile.y) * HALF_H;
      const texture = this.tileTexture(tile.look, tile.crop);
      let sprite = this.sprites.get(tile.id);
      if (!sprite) {
        sprite = this.add.image(x, y, texture).setDepth(tile.x + tile.y);
        const diamond = new Phaser.Geom.Polygon([HALF_W, 16, HALF_W * 2, 24, HALF_W, 32, 0, 24]);
        sprite.setInteractive({ hitArea: diamond, hitAreaCallback: Phaser.Geom.Polygon.Contains, useHandCursor: true });
        sprite.on("pointerdown", () => this.onSelect(tile.id));
        this.sprites.set(tile.id, sprite);
      }
      sprite.setTexture(texture);
      if (tile.id === selected) this.marker.setPosition(x, y).setVisible(true);
    }
  }

  private tileTexture(look: TileLook, crop?: CropId): string {
    const key = `${look}-${crop ?? ""}`;
    if (this.textures.exists(key)) return key;
    const g = this.make.graphics({}, false);
    // 1段ずつ横線を積み、ピクセルの階段状のひし形にする
    for (let row = 0; row < HALF_H * 2; row++) {
      const half = row < HALF_H ? (row + 1) * 2 : (HALF_H * 2 - row) * 2;
      g.fillStyle(ground[look]).fillRect(HALF_W - half, 16 + row, half * 2, 1);
      g.fillStyle(0x000000, 0.18).fillRect(HALF_W - half, 16 + row, 2, 1).fillRect(HALF_W + half - 2, 16 + row, 2, 1);
    }
    if (look === "water") {
      g.fillStyle(0xa8d8f0).fillRect(10, 22, 5, 1).fillRect(18, 26, 5, 1);
    } else if (look === "grass" || look === "owned") {
      g.fillStyle(0x4f7f3a).fillRect(11, 22, 1, 2).fillRect(20, 25, 1, 2).fillRect(15, 28, 1, 2);
    } else if (look === "other") {
      g.fillStyle(0xe8d8b0).fillRect(11, 17, 10, 7);
      g.fillStyle(0xb5523b).fillRect(9, 13, 14, 4).fillRect(12, 11, 8, 2);
      g.fillStyle(0x6b4630).fillRect(15, 20, 3, 4);
    } else {
      this.drawCrop(g, look, crop);
    }
    g.generateTexture(key, HALF_W * 2, TEXTURE_H);
    g.destroy();
    return key;
  }

  private drawCrop(g: Phaser.GameObjects.Graphics, look: TileLook, crop?: CropId) {
    const spots = [[16, 20], [10, 23], [22, 23], [16, 26]] as const;
    const height = { sprout: 2, growing: 5, mature: 8 }[look as "sprout" | "growing" | "mature"] ?? 0;
    for (const [x, y] of spots) {
      g.fillStyle(0x5f3b25).fillRect(x - 3, y, 6, 1);
      if (height === 0) continue;
      g.fillStyle(0x3f8f3a).fillRect(x, y - height, 1, height).fillRect(x - 1, y - Math.ceil(height / 2), 3, 1);
      if (look === "mature" && crop) g.fillStyle(cropColors[crop]).fillRect(x - 1, y - height - 1, 3, 4);
    }
  }

  private markerTexture(): string {
    const g = this.make.graphics({}, false);
    for (let row = 0; row < HALF_H * 2; row++) {
      const half = row < HALF_H ? (row + 1) * 2 : (HALF_H * 2 - row) * 2;
      g.fillStyle(0xffffff).fillRect(HALF_W - half, 16 + row, 2, 1).fillRect(HALF_W + half - 2, 16 + row, 2, 1);
    }
    g.generateTexture("marker", HALF_W * 2, TEXTURE_H);
    g.destroy();
    return "marker";
  }
}

/** 地図を表示し、片付ける関数を返す。 */
export function startTown(parent: HTMLElement, onSelect: (id: string) => void, onReady: (scene: TownScene) => void): () => void {
  const game = new Phaser.Game({
    type: Phaser.AUTO,
    parent,
    pixelArt: true,
    backgroundColor: "#cfe8ef",
    scale: { mode: Phaser.Scale.RESIZE },
    audio: { noAudio: true },
    banner: false,
    scene: new TownScene(onSelect, onReady),
  });
  return () => game.destroy(true);
}
