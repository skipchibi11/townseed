import { expect, test } from "vitest";
import type { Field, Planting } from "./api";
import { advance, DAY, facilitiesLook, fieldLook, formatGameTime, formatRemaining, growth, itemName, parseAmount } from "./game";

const planting: Planting = { id: "p", crop: "carrot", status: "growing", startedAt: DAY, maturesAt: 3 * DAY };
const field: Field = { id: "f", parcelId: "x", planting };

test("現実の1時間でゲーム内の1日が進む", () => {
  expect(advance({ seconds: DAY, rate: 24 }, 60 * 60 * 1000)).toBe(2 * DAY);
});

test("ゲーム内時間を日付と時刻で表す", () => {
  expect(formatGameTime(0)).toBe("1日目 00:00");
  expect(formatGameTime(DAY + 13 * 3600 + 5 * 60)).toBe("2日目 13:05");
});

test("成長の割合は0から1の範囲に収まる", () => {
  expect(growth(planting, 0)).toBe(0);
  expect(growth(planting, 2 * DAY)).toBe(0.5);
  expect(growth(planting, 9 * DAY)).toBe(1);
  expect(growth({ ...planting, startedAt: null, maturesAt: null }, DAY)).toBe(0);
});

test("残り時間を現実時間で表す", () => {
  expect(formatRemaining(planting, DAY, 24)).toBe("あと約2時間");
  expect(formatRemaining(planting, 3 * DAY - 24 * 90, 24)).toBe("あと約2分");
  expect(formatRemaining(planting, 3 * DAY, 24)).toBe("収穫できます");
});

test("畑の見た目は成長に応じて変わる", () => {
  expect(fieldLook(undefined, 0)).toBe("owned");
  expect(fieldLook({ ...field, planting: null }, 0)).toBe("soil");
  expect(fieldLook(field, DAY)).toBe("sprout");
  expect(fieldLook(field, 2 * DAY)).toBe("growing");
  expect(fieldLook(field, 3 * DAY)).toBe("mature");
});

test("品目を日本語で表す", () => {
  expect(itemName("wheat")).toBe("小麦");
  expect(itemName("wheat_seed")).toBe("小麦の種");
  expect(itemName("bread")).toBe("パン");
});

test("金額と数量は、1以上の整数だけを受け付ける", () => {
  expect(parseAmount("120")).toBe(120);
  expect(parseAmount("9007199254740991")).toBe(Number.MAX_SAFE_INTEGER);
  for (const text of ["", "0", "-1", "1.5", "1e3", "9007199254740992"]) expect(parseAmount(text)).toBeNull();
});

test("設備は設置が済んでから地図に出し、製造中と陳列中を区別する", () => {
  const workshop = { id: "w", parcelId: "p", status: "ready", run: null } as const;
  const run = { id: "r", recipe: "flour", batches: 1, output: 3, status: "in_progress", startedAt: 0, completesAt: DAY } as const;
  const shop = { id: "s", parcelId: "p", status: "ready", displays: [] };
  const display = { id: "d", shelf: 1, item: "bread", unitPrice: 40, quantity: 3, remaining: 3, status: "open" } as const;

  expect(facilitiesLook(undefined, undefined)).toEqual({});
  expect(facilitiesLook({ ...workshop, status: "pending" }, { ...shop, status: "cancelled" })).toEqual({});
  expect(facilitiesLook({ ...workshop, status: "paying" }, { ...shop, status: "ready" })).toEqual({ workshop: "idle", shop: "empty" });
  expect(facilitiesLook({ ...workshop, run }, { ...shop, status: "ready", displays: [display] })).toEqual({ workshop: "working", shop: "stocked" });
  expect(facilitiesLook({ ...workshop, run: { ...run, status: "completed" } }, { ...shop, status: "ready", displays: [{ ...display, status: "sold_out" }] }))
    .toEqual({ workshop: "idle", shop: "empty" });
});
