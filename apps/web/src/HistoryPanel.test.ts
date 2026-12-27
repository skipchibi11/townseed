import { expect, test } from "vitest";
import { prepend } from "./HistoryPanel";

const page = (ids: number[], nextBefore: number | null) => ({
  transactions: ids.map((id) => ({ id, amount: 1, reason: "goods_purchase", occurredAt: "2026-12-27T00:00:00Z" })),
  nextBefore,
});

test("新しい取引を加えても、読み込んだ続きを残す", () => {
  expect(prepend(page([5, 4, 3], 3), page([4, 3, 2, 1], null))).toEqual(page([5, 4, 3, 2, 1], null));
});

test("間の取引が抜ける場合は、最新の取引だけにする", () => {
  expect(prepend(page([9, 8], 8), page([4, 3], 3))).toEqual(page([9, 8], 8));
  expect(prepend(page([1], null), page([], null))).toEqual(page([1], null));
});
