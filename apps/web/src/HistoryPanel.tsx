import { useCallback, useEffect, useState } from "react";
import { type Account, type Api, ApiError, type Transaction } from "./api";
import { formatMoney, transactionName } from "./game";

type Page = { transactions: Transaction[]; nextBefore: number | null };

type Props = { api: Api; account: Account | null | undefined; onUnauthorized: () => void };

export function HistoryPanel({ api, account, onUnauthorized }: Props) {
  const [page, setPage] = useState<Page | null>(null);
  const [failed, setFailed] = useState(false);
  const [busy, setBusy] = useState(false);
  const balance = account?.balance;

  const fail = useCallback((error: unknown) => {
    if (error instanceof ApiError && error.status === 401) onUnauthorized();
    else setFailed(true);
  }, [onUnauthorized]);

  const loadNewest = useCallback(() => {
    let cancelled = false;
    setFailed(false);
    api.transactions().then(
      (newest) => {
        if (!cancelled) setPage((shown) => prepend(newest, shown));
      },
      (error) => {
        if (!cancelled) fail(error);
      },
    );
    return () => {
      cancelled = true;
    };
  }, [api, fail]);

  // 残高が変わったら、新しい取引を読み込む
  useEffect(() => loadNewest(), [loadNewest, balance]);

  const loadOlder = async (before: number) => {
    setBusy(true);
    setFailed(false);
    try {
      const older = await api.transactions(before);
      // 待つ間に先頭から読み直していたら、続きにならないため捨てる
      setPage((shown) =>
        shown?.nextBefore === before ? { transactions: [...shown.transactions, ...older.transactions], nextBefore: older.nextBefore } : shown);
    } catch (error) {
      fail(error);
    } finally {
      setBusy(false);
    }
  };

  return (
    <section>
      <h2>取引履歴</h2>
      {failed && <p role="alert">取引履歴を読み込めませんでした <button type="button" onClick={loadNewest}>再試行</button></p>}
      {!page && !failed && <p role="status">読み込んでいます</p>}
      {page?.transactions.length === 0 && <p>まだ取引がありません</p>}
      {page && page.transactions.length > 0 && (
        <ul className="rows">
          {page.transactions.map((t) => (
            <li key={t.id}>
              <span>
                {transactionName(t)}
                <small>{new Date(t.occurredAt).toLocaleString("ja-JP", { dateStyle: "short", timeStyle: "short" })}</small>
              </span>
              <span className={t.amount > 0 ? "income" : undefined}>{t.amount > 0 ? "+" : ""}{formatMoney(t.amount)}</span>
            </li>
          ))}
        </ul>
      )}
      {page && page.nextBefore !== null && (
        <button type="button" className="plain" disabled={busy} onClick={() => loadOlder(page.nextBefore!)}>さらに表示</button>
      )}
    </section>
  );
}

/** 最新の取引を、表示中の取引の前に加える。間が空く場合は最新の取引だけにする。 */
export function prepend(newest: Page, shown: Page | null): Page {
  const top = shown?.transactions[0]?.id;
  if (!shown || top === undefined) return newest;
  const overlap = newest.transactions.findIndex((t) => t.id === top);
  if (overlap < 0) return newest;
  return { transactions: [...newest.transactions.slice(0, overlap), ...shown.transactions], nextBefore: shown.nextBefore };
}
