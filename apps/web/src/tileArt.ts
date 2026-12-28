import type { CropId, Stage } from "./api";
import type { Facilities, HouseLook, TileLook } from "./game";
import type { RoadTile } from "./streets";

// マスのドット絵。1ドットずつ塗るだけで、Phaserには依存しない。

export const TILE_W = 64;
export const TILE_H = 32;
export const TILE_TOP = 44; // ひし形より上の、木や家を描くための余白
const SIDE = 8; // 地面の厚み
export const ART_H = TILE_TOP + TILE_H + SIDE;
const CX = TILE_W / 2;

/** 描画先。CanvasRenderingContext2Dのうち、使う機能だけを求める。 */
export type Dots = { fillStyle: unknown; fillRect(x: number, y: number, w: number, h: number): void };

const palette: Record<string, string> = {
  d: "#2f6b3a", g: "#4f9a45", G: "#8ad163",
  q: "#c25a1e", o: "#f58a34", O: "#ffbe70",
  m: "#a92c3a", r: "#e8493f", R: "#ff9484",
  u: "#b98328", y: "#f7cf4b", Y: "#fff0a0",
  s: "#a37040", t: "#dcae6b", T: "#f5d9a4",
  n: "#6e4a30", b: "#a8744a", B: "#d3a26c",
  w: "#fffdf0", p: "#ffa6bf",
};

const sprout = [
  ".dd...dd.",
  "dGGd.dGGd",
  ".dGGdGGd.",
  "..ddgdd..",
  "....g....",
];

const growing: Record<CropId, string[]> = {
  carrot: [
    "...d.d.d...",
    "..dGdGdGd..",
    ".dGgdGdgGd.",
    "..dgGgGgd..",
    "...dgggd...",
    "....dgd....",
  ],
  potato: [
    "...ddddd...",
    "..dGGgGGd..",
    ".dGgGGgGGd.",
    "dGGgdGGdgGd",
    "dgGGggGGggd",
    ".ddggdggdd.",
    "...ddddd...",
  ],
  tomato: [
    ".....n.....",
    "....dnd....",
    "..ddGnGdd..",
    ".dGGgngGGd.",
    "..dyGnGyd..",
    ".dGGgnGGgd.",
    "..ddgnyGd..",
    "....dndd...",
    ".....n.....",
  ],
  wheat: [
    "..G..G..G..",
    ".GG.GG.GG..",
    "..gG.gG.gG.",
    "..g..g..g..",
    ".Gg.Gg.Gg..",
    "..gG.gG.gG.",
    "..g..g..g..",
    "..dd.d.dd..",
  ],
  strawberry: [
    "...ddddd...",
    ".ddGGgGGdd.",
    "dGGgwwGgGGd",
    "dgGGwygGwwd",
    ".ddgGGggyd.",
    "...ddddd...",
  ],
};

const mature: Record<CropId, string[]> = {
  carrot: [
    "..d..d..d..",
    ".dGddGddGd.",
    "dGGgdGdgGGd",
    ".dgGgGgGgd.",
    "..ddgggdd..",
    "..qqdgdqq..",
    ".qOOoooooq.",
    ".qOoooqqoq.",
    ".qOoooooq..",
    "..qqooooq..",
    "...qoooq...",
    "....qqq....",
  ],
  potato: [
    "...dwwdd...",
    "..dGwywGd..",
    ".dGgGwGGww.",
    "dGGgdGGgwyw",
    "dgGGggGGgwd",
    ".ddggdggdd.",
    ".ssssdssss.",
    "sTTttsTTtts",
    "sTttssTtsts",
    "sttttstttts",
    ".ssss.ssss.",
  ],
  tomato: [
    ".....n.....",
    "...ddndd...",
    "..dGGnGGd..",
    ".mmmGngGGd.",
    "mRRrmnGmmm.",
    "mRrrmgmRRrm",
    "mrrrmGmRrrm",
    ".mmmmmmrrrm",
    "..dmRRrmmm.",
    "..dmRrrmd..",
    "...mrrrm...",
    "....mmm....",
  ],
  wheat: [
    "..u...u...u..",
    ".uYu.uYu.uYu.",
    ".uYyuuYyuuYyu",
    "uYyu.uYyu.yYu",
    "uyYyuyYyuyYyu",
    ".uyyu.yyuuyyu",
    "..uu.uuu.uuu.",
    "...y..y..y...",
    "...y..y..y...",
    "..uyuuyuuyu..",
    "...y..y..y...",
    "...u..u..u...",
  ],
  strawberry: [
    "....ddddd....",
    "..ddGGgGGdd..",
    ".dGGwwGGgGGd.",
    "dGgwyywGGggGd",
    ".dGgwwgGdGgd.",
    ".mdddmgmdddm.",
    "mRrdrrmRrdrrm",
    "mRYrrYmRYrrYm",
    "mrrrrrmrrrrrm",
    ".mrYrm.mrYrm.",
    "..mmm...mmm..",
  ],
};

const signpost = [
  "nnnnnnnnnnn",
  "nBBGBBBGBBn",
  "nBGGGBGGGBn",
  "nBBGGGGGBBn",
  "nBBBBGBBBBn",
  "nbbbbGbbbbn",
  "nnnnnnnnnnn",
  "....nbn....",
  "....nbn....",
  "....nbn....",
];

const housePlan = [
  "nnnnnnnnnnn",
  "nwwwwmwwwwn",
  "nwwwmrmwwwn",
  "nwwmrrrmwwn",
  "nwmrrrrrmwn",
  "nwwnTnTnwwn",
  "nwwnTnnnwwn",
  "nnnnnnnnnnn",
  "....nbn....",
  "....nbn....",
  "....nbn....",
];

const saleSign = [
  "nnnnnnnnn",
  "nwwwwwwwn",
  "nwyyyyywn",
  "nwwwwwwwn",
  "nnnnnnnnn",
  "...nbn...",
  "...nbn...",
  "...nbn...",
];

const duck = [
  "...yyy....",
  "..yYyny...",
  "..yyyyoo..",
  "yy.yyy....",
  "yYyyyyyy..",
  ".yyYYyyy..",
  "..yyyyy...",
];

/** 座標から決まる0〜15の値。同じマスはいつも同じ絵になる。 */
export function tileVariant(x: number, y: number): number {
  let hash = Math.imul(x + 1, 0x9e3779b1) ^ Math.imul(y + 1, 0x85ebca6b);
  hash = Math.imul(hash ^ (hash >>> 15), 0x2c1b3c6d);
  return (hash ^ (hash >>> 13)) >>> 28;
}

/** 背の高い木を避け、花だけの草地にする。 */
export function flowersOnly(variant: number): number {
  return 6 + (variant % 4);
}

/** 売り出し中の札。木や設備と重ならないよう、手前の角に立てる。 */
export function paintSaleSign(c: Dots) {
  stamp(c, saleSign, CX, TILE_TOP + 29);
}

/** 地面の上の物。自分の区画（mine）は柵で囲む。地面は、人が手前のマスに隠れないよう、paintGroundで別に描く。 */
export function paintTile(c: Dots, look: Exclude<TileLook, "business" | "residential">, crop: CropId | undefined, variant: number, mine = false) {
  if (look === "water") return paintWater(c, variant);
  if (look === "grass") return paintMeadow(c, variant);
  if (look === "sale") {
    paintMeadow(c, variant);
    return paintSaleSign(c);
  }

  if (mine) fence(c);
  if (look === "owned") {
    stamp(c, signpost, CX, TILE_TOP + 20);
    flower(c, 16, TILE_TOP + 17, "#ffffff");
    flower(c, 47, TILE_TOP + 18, "#ffa6bf");
    return;
  }
  soilBed(c);
  if (look === "soil") return;
  const art = look === "sprout" || !crop ? sprout : (look === "growing" ? growing : mature)[crop];
  for (const [x, y] of [[32, 13], [19, 19], [45, 19], [32, 26]] as const) {
    dot(c, "#6b4129", x - 6, TILE_TOP + y - 1, 12, 2);
    stamp(c, art, x, TILE_TOP + y);
  }
}

/** 道と橋の地面。variantで石の並びと草花を、stageで景観の段階を変える。橋は段階によらず同じ絵になる。 */
export function paintRoad(c: Dots, kind: RoadTile["kind"], variant: number, stage: Stage) {
  const bridge = kind === "bridge";
  paintGround(c, bridge);
  if (bridge) paintWater(c, 15);
  const plaza = !bridge && hasFountain(kind, variant, stage);
  for (let row = 0; row < TILE_H; row++) {
    for (let x = CX - halfWidth(row); x < CX + halfWidth(row); x++) {
      const { u, v } = inTile(x, row);
      const across = Math.min(kind === "column" ? 1 : Math.abs(v - 0.5), kind === "column" || kind === "crossing" ? Math.abs(u - 0.5) : 1);
      let color: string | undefined;
      if (bridge) color = across > 0.33 ? undefined : plank(u, across);
      else if (stage === 1) color = dirt(x, row, across, variant);
      else if (across <= 0.33) color = cobble(u, v, across, variant);
      else if (plaza) color = cobble(u, v, 0, variant + 2); // 噴水のまわりは、角まで石を敷く
      if (color) dot(c, color, x, TILE_TOP + row);
    }
  }
  if (bridge) return;
  if (stage >= 3) return paintBeds(c, kind, variant, stage);
  if (kind === "crossing") {
    for (const [x, y, color] of [[7, 16, "#ffa6bf"], [56, 16, "#ffffff"], [32, 27, "#ffd95c"]] as const) flower(c, x, TILE_TOP + y - 1, color);
  } else if (kind === "column" && variant % 3 === 0) {
    flower(c, 13, TILE_TOP + 12, "#ffa6bf");
    flower(c, 51, TILE_TOP + 18, "#ffd95c");
  } else if (kind === "row" && variant % 3 === 0) {
    flower(c, 21, TILE_TOP + 23, "#ffffff");
    flower(c, 45, TILE_TOP + 8, "#ffa6bf");
  }
}

/** マスの中の位置（0〜1）。uは右下、vは左下へ進む。 */
function inTile(x: number, row: number) {
  const u = ((x + 0.5 - CX) / CX + (row + 0.5) / (TILE_H / 2)) / 2;
  return { u, v: u - (x + 0.5 - CX) / CX };
}

/** 踏み固めた土の道。縁を不ぞろいにし、小石と草を散らす。 */
function dirt(x: number, row: number, across: number, variant: number): string | undefined {
  const grain = tileVariant(x + variant * 64, row);
  const edge = 0.25 + (tileVariant((x >> 2) + variant * 16, row >> 1) % 4) * 0.02;
  if (across > edge) return undefined;
  if (across > edge - 0.04) return "#b98f5c";
  if (grain === 0) return "#e8d0a4";
  if (grain === 1) return "#b98f5c";
  // 中央には、草の残る筋
  if (across < 0.05 && grain < 6) return "#a9b868";
  return grain < 9 ? "#cfa670" : "#d6b07c";
}

/** 街灯と花壇の段階から、道端に花壇を作る。店の扉へ通る場所は空ける。 */
function paintBeds(c: Dots, kind: RoadTile["kind"], variant: number, stage: Stage) {
  if (kind === "crossing") {
    flower(c, 7, TILE_TOP + 15, "#ffa6bf");
    flower(c, 32, TILE_TOP + 26, "#ffd95c");
    return;
  }
  if (!hasBench(kind, variant, stage)) bed(c, kind, 0.09, 0.45, 0.88, variant);
  bed(c, kind, 0.91, 0.15, 0.85, variant + 1);
}

/** 道に沿った花壇。acrossは道を横切る向き、fromとtoは道に沿った向きの位置。 */
function bed(c: Dots, kind: RoadTile["kind"], across: number, from: number, to: number, variant: number) {
  const at = (along: number) => {
    const [u, v] = kind === "column" ? [across, along] : [along, across];
    return { x: Math.round(CX + (u - v) * CX), y: TILE_TOP + Math.round(((u + v) * TILE_H) / 2) };
  };
  const steps = Math.round((to - from) * CX);
  for (let i = 0; i <= steps; i++) {
    const { x, y } = at(from + ((to - from) * i) / steps);
    dot(c, i % 3 === 0 ? "#6fb552" : "#4f9a45", x, y - 2, 1, 3);
    dot(c, "#a8744a", x, y + 1);
    dot(c, "#efe3c8", x, y + 2);
  }
  const colors = ["#ffa6bf", "#fffdf0", "#ffd95c", "#e8705c", "#c9a8e8"];
  for (let i = 2; i < steps; i += 5) {
    const { x, y } = at(from + ((to - from) * i) / steps);
    const color = colors[(i + variant) % colors.length]!;
    dot(c, color, x - 1, y - 3, 3);
    dot(c, color, x, y - 4, 1, 3);
    dot(c, color === "#ffd95c" ? "#e8893a" : "#fff0a0", x, y - 3);
  }
}

export const hasLamp = (kind: RoadTile["kind"], stage: Stage) => kind === "crossing" && stage >= 3;
export const hasFountain = (kind: RoadTile["kind"], variant: number, stage: Stage) => kind === "crossing" && variant % 2 === 1 && stage >= 4;
export const hasBench = (kind: RoadTile["kind"], variant: number, stage: Stage) =>
  (kind === "column" || kind === "row") && variant % 4 === 2 && stage >= 4;

/** 道の奥側に置くベンチ。住民は手前を通る。 */
export function paintBench(c: Dots, kind: "column" | "row") {
  // columnでは左下へ、rowでは右下へ伸び、座面は道の側へ張り出す。columnでは、店の扉へ通る場所を空ける
  const [x0, y0, way] = kind === "column" ? [21, TILE_TOP + 7, -1] : [38, TILE_TOP + 5, 1];
  const length = 15;
  for (let i = 0; i < length; i++) {
    const x = x0 + way * i;
    const y = y0 + Math.floor(i / 2);
    const end = i === 1 || i === length - 2;
    if (end) dot(c, "#4d5f57", x, y - 10, 1, 11);
    dot(c, "#c98f58", x, y - 11, 1, 2);
    dot(c, "#b5794a", x, y - 8, 1, 2);
    for (let depth = 1; depth <= 3; depth++) dot(c, depth === 2 ? "#d3a26c" : "#f0c78f", x - way * depth * 2, y - 5 + depth, 1, 2);
    dot(c, "#8a5a3a", x - way * 6, y);
    if (end) dot(c, "#4d5f57", x - way * 6, y, 1, 4);
  }
  // 座面のすき間を埋める
  for (let i = 0; i < length; i++) {
    const y = y0 + Math.floor(i / 2);
    for (const depth of [1, 3, 5]) dot(c, "#e3b67e", x0 + way * (i - depth), y - 5 + Math.ceil(depth / 2), 1, 1);
  }
}

export const fountainFrames = 3;

/** 交差点の奥の角に置く、2段の噴水。frameで水の動きを変える。 */
export function paintFountain(c: Dots, frame: number) {
  const y = TILE_TOP + 4;
  disc(c, "#a89f8c", CX, y + 2, 11, 5);
  disc(c, "#e6dfcf", CX, y, 11, 5);
  disc(c, "#5fb6df", CX, y, 9, 3);
  dot(c, "#c8ecf8", CX - 7 + frame * 2, y - 1, 3);
  dot(c, "#c8ecf8", CX + 5 - frame * 2, y + 1, 3);
  dot(c, "#cfc6b3", CX - 1, y - 11, 3, 11);
  dot(c, "#a89f8c", CX + 1, y - 11, 1, 11);
  disc(c, "#a89f8c", CX, y - 10, 5, 2);
  disc(c, "#e6dfcf", CX, y - 11, 5, 2);
  disc(c, "#7cc9ea", CX, y - 11, 3, 1);
  // 吹き上がり、左右へ落ちる水
  dot(c, "#eefaff", CX, y - 17 - (frame === 1 ? 1 : 0), 1, 6);
  for (const side of [-1, 1]) {
    dot(c, "#c8ecf8", CX + side * 2, y - 17 + frame, 1, 2);
    dot(c, "#eefaff", CX + side * 3, y - 15 + frame, 1, 2);
    for (let drop = frame; drop < 8; drop += 3) dot(c, "#c8ecf8", CX + side * 6, y - 9 + drop, 1, 2);
  }
}

function cobble(u: number, v: number, across: number, variant: number): string {
  if (across > 0.29) return "#c9ab78";
  const line = Math.floor(v * 6);
  const along = u * 6 + (line % 2) / 2;
  if ((v * 6) % 1 < 0.15 || along % 1 < 0.15) return "#dcc596";
  return ["#f3e2bd", "#f9edd0", "#f3e2bd", "#f2d3b8", "#f3e2bd", "#eed9ae"][(line * 7 + Math.floor(along) * 3 + variant) % 6]!;
}

function plank(u: number, across: number): string {
  if (across > 0.29) return "#8a5a3a";
  return (u * 10) % 1 < 0.2 ? "#a8744a" : Math.floor(u * 10) % 3 === 0 ? "#dcae6b" : "#d3a26c";
}

/** 橋の欄干。人をはさめるよう、奥と手前を分けて描く。 */
export function paintRail(c: Dots, side: "back" | "front") {
  const v = side === "back" ? 0.18 : 0.82;
  for (let i = 0; i < 32; i++) {
    const u = i / 32;
    const x = Math.round(CX + (u - v) * CX);
    const y = TILE_TOP + Math.floor(((u + v) * TILE_H) / 2);
    dot(c, "#fff3d6", x, y - 6, 1, 2);
    dot(c, "#c9a678", x, y - 4);
    if (i % 8 !== 3) continue;
    dot(c, "#b08a5e", x - 1, y - 8, 3, 9);
    dot(c, "#fffdf0", x - 1, y - 8, 2, 8);
  }
}

/** 道の角に立つ街灯。 */
export function paintLamp(c: Dots) {
  const x = 50;
  const y = TILE_TOP + 14;
  disc(c, "#6fb552", x, y, 4, 1);
  dot(c, "#4d5f57", x - 1, y - 21, 2, 21);
  dot(c, "#7d9186", x - 1, y - 21, 1, 21);
  dot(c, "#4d5f57", x - 4, y - 23, 8, 2);
  dot(c, "#ffd95c", x - 3, y - 30, 6, 7);
  dot(c, "#fff6c8", x - 2, y - 29, 2, 5);
  dot(c, "#4d5f57", x - 4, y - 32, 8, 2);
  dot(c, "#4d5f57", x - 1, y - 34, 2, 2);
}

/** 商工業地。加工場は左、店舗は右に置き、空いている側は石畳のまま残す。 */
export function paintBusiness(c: Dots, { workshop, shop }: Facilities, mine = false) {
  for (let row = 2; row < TILE_H - 2; row++) {
    const half = halfWidth(row) - 4;
    dot(c, "#d8cdb8", CX - half, TILE_TOP + row, half * 2);
    // 石畳の目地。ひし形の辺と平行に引く
    for (let x = CX - half; x < CX + half; x++) {
      if ((x + row * 2) % 16 < 2 || (x - row * 2 + 128) % 16 < 2) dot(c, "#c2b59c", x, TILE_TOP + row);
    }
  }
  if (mine) fence(c);
  if (workshop) paintWorkshop(c, 18, workshop === "working");
  if (shop) paintShop(c, 46, shop === "stocked");
}

/** 屋根の色の組。左の面、左の面の筋、右の面、右の面の筋。 */
const roofs = [
  ["#e58a63", "#c96f4c", "#bf6243", "#a04f35"],
  ["#7fa6cf", "#658cb6", "#5a80aa", "#476a91"],
  ["#8fbf7a", "#74a561", "#669854", "#527f43"],
  ["#d99ab0", "#c07f97", "#b57089", "#985a71"],
] as const;
export const houseColors = roofs.length;

/** 住宅地。住宅がなければ、縄を張った空き地に予定の看板を立てる。colorは屋根の色の番号。 */
export function paintResidential(c: Dots, house: HouseLook | undefined, color: number, mine = false) {
  if (mine) fence(c);
  if (!house) {
    lotRope(c);
    return stamp(c, housePlan, CX, TILE_TOP + 20);
  }
  const base = TILE_TOP + 21; // 家の手前の角。売り出しの札を立てる場所を空ける
  if (house === "building") return paintConstruction(c, base);
  paintHouse(c, base, roofs[color % houseColors]!);
}

/** 空き地の四隅のくいと、手前の2辺の縄。 */
function lotRope(c: Dots) {
  for (let d = 0; d < 22; d++) {
    const y = TILE_TOP + 27 - Math.floor(d / 2);
    for (const x of [CX - 1 - d, CX + d]) dot(c, "#f5d9a4", x, y - 4 + (d % 11 > 2 && d % 11 < 9 ? 1 : 0));
  }
  for (const [x, y] of [[CX, 28], [CX - 22, 17], [CX + 22, 17]] as const) {
    dot(c, "#6e4a30", x - 1, TILE_TOP + y - 6, 3, 7);
    dot(c, "#d3a26c", x - 1, TILE_TOP + y - 6, 2, 6);
  }
}

const HOUSE = 17; // 住宅の横幅の半分

function paintHouse(c: Dots, base: number, [left, leftLine, right, rightLine]: (typeof roofs)[number]) {
  const height = 13;
  for (let d = 0; d < HOUSE; d++) {
    const y = base - Math.floor(d / 2);
    for (const [x, wall, foot] of [[CX - 1 - d, "#fff6df", "#b9ab94"], [CX + d, "#ead9b8", "#978a76"]] as const) {
      dot(c, wall, x, y - height, 1, height);
      dot(c, foot, x, y - 1, 1, 2);
    }
  }
  // 左の壁に扉と窓、右の壁に窓を2つ
  for (let i = 0; i < 6; i++) {
    const y = base - Math.floor((3 + i) / 2);
    dot(c, "#6e4a30", CX - 4 - i, y - 10, 1, 10);
    if (i > 0 && i < 5) dot(c, i === 4 ? "#a8744a" : "#c98f58", CX - 4 - i, y - 9, 1, 9);
  }
  dot(c, "#ffd95c", CX - 6, base - 6);
  for (const [side, from] of [[-1, 11], [1, 3], [1, 10]] as const) {
    for (let i = 0; i < 5; i++) {
      const x = side < 0 ? CX - 1 - from - i : CX + from + i;
      const y = base - Math.floor((from + i) / 2);
      dot(c, "#fffdf0", x, y - 10, 1, 6);
      if (i > 0 && i < 4) dot(c, i === 2 ? "#fffdf0" : "#8cc4e0", x, y - 9, 1, 4);
      dot(c, i % 2 ? "#e8705c" : "#4f9a45", x, y - 4);
    }
  }

  dot(c, "#8c5a45", CX + 6, base - 34, 5, 12);
  dot(c, "#b5765a", CX + 6, base - 34, 2, 12);
  dot(c, "#6e4a30", CX + 5, base - 35, 7, 2);
  const reach = HOUSE + 2;
  const front = base - 11;
  const apex = front - 17;
  for (let d = 0; d < reach; d++) {
    const top = apex + Math.round((d * 8) / reach);
    const bottom = front - Math.floor(d / 2);
    for (let y = top; y <= bottom; y++) {
      const line = (y + Math.floor(d / 2) - apex) % 4 === 3;
      dot(c, y === bottom ? "#fffdf0" : line ? leftLine : left, CX - 1 - d, y);
      dot(c, y === bottom ? "#e6dcc4" : line ? rightLine : right, CX + d, y);
    }
  }
  // 玄関の左右の花
  flower(c, CX - 15, TILE_TOP + 22, "#ffa6bf");
  flower(c, CX + 15, TILE_TOP + 22, "#ffd95c");
}

/** 柱と梁の骨組みと、途中まで張った壁。手前に木材を積む。 */
function paintConstruction(c: Dots, base: number) {
  const height = 15;
  for (let d = 0; d < HOUSE; d++) {
    const y = base - Math.floor(d / 2);
    for (const [x, wood, wall] of [[CX - 1 - d, "#dcae6b", "#f5d9a4"], [CX + d, "#b98a50", "#dcbf8b"]] as const) {
      dot(c, "#b9ab94", x, y - 1, 1, 2);
      dot(c, wall, x, y - 6 + (d % 3 === 0 ? 1 : 0), 1, 5 - (d % 3 === 0 ? 1 : 0));
      if (d % 8 < 2) dot(c, wood, x, y - height, 1, height - 1);
      dot(c, wood, x, y - height, 1, 2);
      dot(c, wood, x, y - 9);
      // 奥の2辺の梁と柱
      const back = base - HOUSE + 1 + Math.floor(d / 2);
      dot(c, "#a37040", x, back - height, 1, 2);
      if (d % 8 < 2 && back - height + 2 < y - height) dot(c, "#a37040", x, back - height, 1, y - back);
    }
  }
  // 屋根の骨組み
  for (let d = 0; d < HOUSE; d += 1) {
    const y = base - height - 13 + Math.round((d * 9) / HOUSE);
    if (d % 2 === 0) dot(c, "#dcae6b", CX - 1 - d, y, 1, 2);
    dot(c, "#dcae6b", CX - 1 - d, y);
    dot(c, "#b98a50", CX + d, y, 1, 2);
  }
  dot(c, "#a37040", CX - 1, base - height - 13, 2, 13);
  for (let row = 0; row < 3; row++) {
    dot(c, row % 2 ? "#d3a26c" : "#f0c78f", 12 + row, TILE_TOP + 20 - row * 2, 11 - row * 2, 2);
    dot(c, "#8a5a3a", 12 + row, TILE_TOP + 20 - row * 2, 1, 2);
  }
}

const FACILITY = 13; // 設備の横幅の半分
const FACILITY_BASE = TILE_TOP + 23; // 設備の手前の角

function walls(c: Dots, cx: number, height: number, left: string, right: string) {
  for (let d = 0; d < FACILITY; d++) {
    const y = FACILITY_BASE - Math.floor(d / 2);
    for (const [x, color] of [[cx - 1 - d, left], [cx + d, right]] as const) {
      dot(c, color, x, y - height, 1, height);
      dot(c, "#8b8172", x, y - 1, 1, 2);
    }
  }
}

function paintWorkshop(c: Dots, cx: number, working: boolean) {
  const base = FACILITY_BASE;
  walls(c, cx, 14, "#d98a66", "#b5654a");
  for (let d = 0; d < FACILITY; d++) {
    for (const up of [5, 9]) {
      dot(c, "#c27453", cx - 1 - d, base - Math.floor(d / 2) - up);
      dot(c, "#9c533c", cx + d, base - Math.floor(d / 2) - up);
    }
  }
  // 左の壁に大きな扉、右の壁に窓。製造中は窓に火の色がともる
  for (let i = 0; i < 6; i++) {
    const y = base - Math.floor((3 + i) / 2);
    dot(c, "#5b4636", cx - 4 - i, y - 9, 1, 9);
    if (i > 0 && i < 5) dot(c, i % 2 ? "#8c6a4c" : "#7a5a40", cx - 4 - i, y - 8, 1, 8);
    dot(c, "#5b4636", cx + 3 + i, y - 10, 1, 6);
    if (i > 0 && i < 5) dot(c, working ? "#ffc34d" : "#6f8796", cx + 3 + i, y - 9, 1, 4);
  }

  dot(c, "#7d4334", cx + 5, base - 37, 5, 17);
  dot(c, "#b5654a", cx + 5, base - 37, 2, 17);
  dot(c, "#5b4636", cx + 4, base - 38, 7, 2);
  const reach = FACILITY + 2;
  const front = base - 12;
  const apex = front - 15;
  for (let d = 0; d < reach; d++) {
    const top = apex + Math.round((d * 7) / reach);
    const bottom = front - Math.floor(d / 2);
    for (let y = top; y <= bottom; y++) {
      const line = (y + Math.floor(d / 2) - apex) % 4 === 3 || y === bottom;
      dot(c, line ? "#6d8798" : "#91abb9", cx - 1 - d, y);
      dot(c, line ? "#465c6b" : "#6d8798", cx + d, y);
    }
  }
  if (!working) return;
  for (const [dx, up, r] of [[8, 42, 3], [11, 48, 4], [7, 55, 4]] as const) {
    disc(c, "#c9ced2", cx + dx, base - up, r);
    disc(c, "#f4f6f6", cx + dx - 1, base - up - 1, r - 1);
  }
}

function paintShop(c: Dots, cx: number, stocked: boolean) {
  const base = FACILITY_BASE;
  const height = 19;
  walls(c, cx, height, "#fff3d6", "#ecd3a8");
  // 平らな屋根
  for (let d = 0; d < FACILITY; d++) {
    const half = Math.floor(d / 2);
    const top = base - height - FACILITY + half;
    const bottom = base - height - half;
    for (const x of [cx - 1 - d, cx + d]) {
      dot(c, "#7fb8a4", x, top, 1, bottom - top + 1);
      dot(c, "#fffdf0", x, top, 1, 2);
      dot(c, "#fffdf0", x, bottom - 1, 1, 2);
    }
  }
  // 左の壁に商品の台、右の壁に扉
  for (let i = 0; i < 9; i++) {
    const y = base - Math.floor((2 + i) / 2);
    dot(c, "#6e4a30", cx - 3 - i, y - 10, 1, 7);
    dot(c, "#b5764a", cx - 3 - i, y - 4, 1, 3);
    if (stocked && i % 3 < 2) dot(c, ["#f58a34", "#e8493f", "#ffd95c"][Math.floor(i / 3)]!, cx - 3 - i, y - 7, 1, 3);
  }
  for (let i = 0; i < 6; i++) {
    const y = base - Math.floor((4 + i) / 2);
    dot(c, "#6e4a30", cx + 4 + i, y - 10, 1, 10);
    if (i > 0 && i < 5) dot(c, "#5f98cf", cx + 4 + i, y - 9, 1, 8);
  }
  // 紅白の日よけ
  for (let d = 0; d < FACILITY + 1; d++) {
    const y = base - 15 - Math.floor(d / 2);
    const red = d % 6 < 3;
    dot(c, red ? "#e8493f" : "#fffdf0", cx - 1 - d, y, 1, 6);
    dot(c, red ? "#b93a38" : "#e6dcc4", cx + d, y, 1, 6);
  }
}

/** 選択中のマスを示す、ひし形の角の枠。 */
export function paintMarker(c: Dots) {
  for (let row = 0; row < TILE_H; row++) {
    const half = halfWidth(row);
    if (half < 48 / 2 && row < TILE_H / 2) continue; // 奥の角は家や木に重なるため描かない
    if (half > 12 && half < 24) continue;
    for (const x of [CX - half, CX + half - 5]) {
      dot(c, "#7a4a2c", x, TILE_TOP + row, 5, 2);
      dot(c, "#fff6c8", x + 1, TILE_TOP + row, 3, 1);
    }
  }
}

/** 選択中のマスの上に浮かぶ矢印。 */
export function paintArrow(c: Dots) {
  const arrow = ["..nnnnn..", "..nYYyn..", "..nYyyn..", "nnnYyynnn", "nYYyyyyun", ".nYyyyun.", "..nyyun..", "...nun...", "....n...."];
  stamp(c, arrow, 5, 9);
}

function dot(c: Dots, color: string, x: number, y: number, w = 1, h = 1) {
  c.fillStyle = color;
  c.fillRect(x, y, w, h);
}

/** 文字で描いた絵を、下端の中央を基準に置く。 */
function stamp(c: Dots, art: string[], x: number, bottom: number) {
  const left = x - Math.floor(art[0]!.length / 2);
  art.forEach((line, row) => {
    [...line].forEach((char, column) => {
      const color = palette[char];
      if (color) dot(c, color, left + column, bottom - art.length + row);
    });
  });
}

/** ひし形の上からrow段目の、中心から端までの幅。 */
function halfWidth(row: number): number {
  return row < TILE_H / 2 ? (row + 1) * 2 : (TILE_H - row) * 2;
}

export function paintGround(c: Dots, water: boolean) {
  const [top, light, lip, left, right] = water
    ? ["#6cc3e8", "#7ccdee", "#4fa6d3", "#4fa6d3", "#3d8dbd"]
    : ["#93d16a", "#9cd873", "#66ad4e", "#b98256", "#94623f"];
  for (let x = 0; x < TILE_W; x++) {
    const distance = x < CX ? CX - x : x - CX + 1;
    const y = TILE_TOP + TILE_H - Math.ceil(distance / 2) + 1;
    dot(c, x < CX ? left : right, x, y, 1, SIDE - 1);
    dot(c, lip, x, y, 1, x % 5 < 2 ? 4 : 3);
  }
  for (let row = 0; row < TILE_H; row++) {
    const half = halfWidth(row);
    dot(c, top, CX - half, TILE_TOP + row, half * 2);
    // マスの境目がわかるよう、奥の縁を明るくする
    if (row < TILE_H / 2) {
      dot(c, light, CX - half, TILE_TOP + row, 4);
      dot(c, light, CX + half - 4, TILE_TOP + row, 4);
    } else {
      dot(c, lip, CX - half, TILE_TOP + row, 2);
      dot(c, lip, CX + half - 2, TILE_TOP + row, 2);
    }
  }
}

function paintWater(c: Dots, variant: number) {
  // 川はy方向に流れるため、x方向の両側を岸にする
  for (let row = 0; row < TILE_H / 2; row++) {
    dot(c, "#f3dfa6", CX - halfWidth(row), TILE_TOP + row, 5);
    dot(c, "#d9f3fb", CX - halfWidth(row) + 5, TILE_TOP + row, 2);
    const front = row + TILE_H / 2;
    dot(c, "#d9f3fb", CX + halfWidth(front) - 7, TILE_TOP + front, 2);
    dot(c, "#f3dfa6", CX + halfWidth(front) - 5, TILE_TOP + front, 5);
  }
  for (const [x, y] of [[26, 9], [40, 14], [20, 19], [33, 25]] as const) {
    dot(c, "#b9e8f8", x, TILE_TOP + y, 5);
    dot(c, "#b9e8f8", x + 4, TILE_TOP + y + 1, 4);
  }
  if (variant % 4 === 0) {
    stamp(c, duck, 32, TILE_TOP + 20);
    dot(c, "#e6f8fd", 27, TILE_TOP + 20, 10);
  } else if (variant % 4 === 1) {
    dot(c, "#3f8f4c", 27, TILE_TOP + 17, 9, 4);
    dot(c, "#6cc060", 28, TILE_TOP + 17, 7, 3);
    dot(c, "#ffa6bf", 30, TILE_TOP + 15, 4, 3);
    dot(c, "#fff0a0", 31, TILE_TOP + 15, 2);
  }
}

function paintMeadow(c: Dots, variant: number) {
  for (const [x, y] of [[22, 11], [43, 15], [14, 17], [36, 25]] as const) tuft(c, x, TILE_TOP + y);
  if (variant < 3) {
    tree(c, "#2f7a45", "#4ea556", "#86cf6b", variant === 0 ? "#e8493f" : undefined);
  } else if (variant === 3) {
    tree(c, "#c9688c", "#f596b4", "#ffc9d8");
  } else if (variant < 6) {
    disc(c, "#2f7a45", 27, TILE_TOP + 14, 6);
    disc(c, "#2f7a45", 36, TILE_TOP + 15, 7);
    disc(c, "#5fb45a", 27, TILE_TOP + 13, 5);
    disc(c, "#5fb45a", 36, TILE_TOP + 14, 6);
    disc(c, "#93d874", 35, TILE_TOP + 11, 2);
    for (const [x, y] of [[25, 12], [32, 16], [39, 13]] as const) dot(c, "#ffa6bf", x, TILE_TOP + y, 2, 2);
  } else if (variant < 10) {
    const colors = ["#ffffff", "#ffa6bf", "#ffd95c"];
    [[28, 9], [18, 15], [38, 19], [28, 23], [47, 16]].forEach(([x, y], i) => flower(c, x!, TILE_TOP + y!, colors[(i + variant) % 3]!));
  } else if (variant === 10) {
    disc(c, "#8a8f98", 32, TILE_TOP + 15, 6);
    disc(c, "#b9bec4", 31, TILE_TOP + 14, 5);
    disc(c, "#dfe3e4", 30, TILE_TOP + 12, 2);
    flower(c, 41, TILE_TOP + 19, "#ffffff");
  }
}

/** 自分の区画の目印。奥の2辺に柵を立てる。 */
function fence(c: Dots) {
  for (let d = 0; d < 28; d++) {
    const y = TILE_TOP + 2 + Math.floor(d / 2);
    for (const x of [CX - 1 - d, CX + d]) {
      dot(c, "#fff3d6", x, y - 6, 1, 2);
      dot(c, "#fff3d6", x, y - 2, 1, 2);
      dot(c, "#c9a678", x, y - 4);
      dot(c, "#c9a678", x, y);
    }
  }
  for (const d of [0, 9, 18, 27]) {
    const y = TILE_TOP + 2 + Math.floor(d / 2);
    for (const x of d === 0 ? [CX - 1] : [CX - 2 - d, CX + d]) {
      dot(c, "#b08a5e", x - 1, y - 9, 4, 12);
      dot(c, "#fffdf0", x, y - 9, 2, 11);
    }
  }
}

function soilBed(c: Dots) {
  for (let row = 4; row < TILE_H - 3; row++) {
    const half = halfWidth(row) - 8;
    if (half <= 0) continue;
    dot(c, "#7a4a2e", CX - half, TILE_TOP + row, half * 2);
    if (half > 2) dot(c, "#a86e46", CX - half + 2, TILE_TOP + row, half * 2 - 4);
  }
  // 畝の筋
  for (const offset of [-14, -5, 4, 13]) {
    for (let i = -18; i < 18; i++) {
      const x = CX + i + offset;
      const y = 16 + Math.floor(i / 2) - Math.floor(offset / 2);
      if (y < 5 || y > TILE_H - 5 || Math.abs(x - CX) > halfWidth(y) - 12) continue;
      dot(c, "#8a5636", x, TILE_TOP + y, 1, 2);
      dot(c, "#c48a5c", x, TILE_TOP + y - 1);
    }
  }
}

function tree(c: Dots, dark: string, mid: string, light: string, fruit?: string) {
  const y = TILE_TOP + 20;
  disc(c, "#6fb552", CX, y - 1, 7, 3);
  dot(c, "#6e4a30", CX - 3, y - 12, 6, 12);
  dot(c, "#a8744a", CX - 2, y - 12, 3, 12);
  const leaves = [[-8, -17, 8], [8, -17, 8], [0, -26, 10], [0, -16, 8]] as const;
  for (const [dx, dy, r] of leaves) disc(c, dark, CX + dx, y + dy, r);
  for (const [dx, dy, r] of leaves) disc(c, mid, CX + dx, y + dy - 1, r - 1);
  for (const [dx, dy, r] of [[-4, -30, 4], [-10, -20, 3], [6, -21, 3]] as const) disc(c, light, CX + dx, y + dy, r);
  if (!fruit) return;
  for (const [dx, dy] of [[-10, -14], [1, -20], [9, -14], [5, -29]] as const) {
    disc(c, fruit, CX + dx, y + dy, 2);
    dot(c, "#ffd0c4", CX + dx - 1, y + dy - 1);
  }
}

function disc(c: Dots, color: string, x: number, y: number, rx: number, ry = rx) {
  for (let dy = -ry; dy <= ry; dy++) {
    const half = Math.round(rx * Math.sqrt(1 - (dy / (ry + 0.5)) ** 2));
    dot(c, color, x - half, y + dy, half * 2 + 1);
  }
}

function tuft(c: Dots, x: number, y: number) {
  dot(c, "#66ad4e", x, y, 1, 2);
  dot(c, "#66ad4e", x + 2, y - 1, 1, 3);
  dot(c, "#66ad4e", x + 4, y, 1, 2);
}

function flower(c: Dots, x: number, y: number, color: string) {
  dot(c, "#4f9a45", x, y + 2, 1, 3);
  dot(c, color, x - 1, y - 1, 3, 3);
  dot(c, color, x - 2, y, 5);
  dot(c, color, x, y - 2, 1, 5);
  dot(c, color === "#ffd95c" ? "#e8893a" : "#ffd95c", x, y);
}
