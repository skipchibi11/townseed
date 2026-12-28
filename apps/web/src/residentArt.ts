import type { Dots } from "./tileArt";

// 歩く住民のドット絵。

export const RESIDENT_W = 14;
export const RESIDENT_H = 16;

/** 描き分ける状態。向きは左を描き、右は反転する。 */
export type Pose = { look: number; back: boolean; frame: number; bag: boolean };

const LOOKS = [
  { hair: "#6e4a30", clothes: "#e8705c", shade: "#b95046", legs: "#5f98cf", style: "short" },
  { hair: "#f0c050", clothes: "#8fc4ea", shade: "#5f98cf", legs: "#a27fcb", style: "long" },
  { hair: "#3f3a44", clothes: "#ffd95c", shade: "#d9a93a", legs: "#6d8798", style: "short" },
  { hair: "#c25a1e", clothes: "#86cf6b", shade: "#4ea556", legs: "#8a5a3a", style: "long" },
  { hair: "#e3ddd2", clothes: "#c9a8e8", shade: "#a27fcb", legs: "#5b6b62", style: "short" },
  { hair: "#8a5a3a", clothes: "#ffa6bf", shade: "#dc7896", legs: "#fff3d6", style: "hat" },
  { hair: "#3f3a44", clothes: "#fffdf0", shade: "#d8cdb8", legs: "#e8705c", style: "long" },
  { hair: "#a8744a", clothes: "#7fb8a4", shade: "#558c7a", legs: "#3f6797", style: "hat" },
] as const;

export const lookCount = LOOKS.length;

/** frameが0なら立ち姿、1と2は歩く足取り。 */
export function paintResident(c: Dots, { look, back, frame, bag }: Pose) {
  const { hair, clothes, shade, legs, style } = LOOKS[look % LOOKS.length]!;
  const dot = (color: string, x: number, y: number, w = 1, h = 1) => {
    c.fillStyle = color;
    c.fillRect(x, y, w, h);
  };
  const bottom = RESIDENT_H - 1;
  const top = frame === 0 ? 1 : 0; // 歩くと少し弾む
  dot("#b99f6d", 3, bottom, 8);
  // 足
  dot(legs, 5, bottom - 3, 4);
  const [left, right] = frame === 1 ? [2, 1] : frame === 2 ? [1, 2] : [2, 2];
  dot(legs, 5, bottom - 2, 1, left - 1);
  dot("#5b4636", 5, bottom - 3 + left);
  dot(legs, 8, bottom - 2, 1, right - 1);
  dot("#5b4636", 8, bottom - 3 + right);
  // 体と腕
  dot(clothes, 4, top + 7, 6, 4);
  dot(shade, 9, top + 7, 1, 4);
  dot(shade, 4, top + 10, 6);
  dot("#ffd9b8", 3, top + (frame === 1 ? 8 : 9), 1, 2);
  dot("#ffd9b8", 10, top + (frame === 2 ? 8 : 9), 1, 2);
  // 頭
  dot(hair, 4, top, 6);
  dot(hair, 3, top + 1, 8, 5);
  if (!back) {
    dot("#ffd9b8", 4, top + 3, 5, 4);
    dot("#4a3428", 4, top + 4);
    dot("#4a3428", 7, top + 4);
    dot("#ffa6a0", 5, top + 5);
    dot("#ffa6a0", 8, top + 5);
  } else {
    dot(hair, 4, top + 6, 6);
  }
  if (style === "long") dot(hair, 9, top + 5, 2, 4);
  if (style === "hat") {
    dot("#f5d9a4", 4, top, 6, 2);
    dot("#dcae6b", 2, top + 2, 10);
  }
  if (bag) {
    dot("#8a5a3a", 11, top + 8, 1, 2);
    dot("#d3a26c", 10, top + 10, 4, 4);
    dot("#f5d9a4", 10, top + 10, 4);
    dot("#e8493f", 11, top + 12, 2);
  }
}
