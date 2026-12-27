import { type FormEvent, type ReactNode, useCallback, useState } from "react";
import type { Account, Api, Listing, MarketPrice, Order, Stock } from "./api";
import { cropNames, formatMoney, goodsNames, itemName, listingStatus, orderStatus, parseAmount } from "./game";
import { usePoll } from "./usePoll";
import type { useTown } from "./useTown";

type Market = { listings: Listing[]; mine: Listing[]; orders: Order[]; prices: MarketPrice[] };

type Props = {
  api: Api;
  stocks: Stock[];
  account: Account | null | undefined;
  onUnauthorized: () => void;
  actions: Pick<ReturnType<typeof useTown>, "busy" | "run" | "withKey">;
};

const items = [...Object.keys(cropNames).flatMap((crop) => [crop, `${crop}_seed`]), ...Object.keys(goodsNames)];

export function MarketPanel({ api, stocks, account, onUnauthorized, actions }: Props) {
  const [market, setMarket] = useState<Market | null>(null);
  const [filter, setFilter] = useState("");
  const { busy, run, withKey } = actions;

  const load = useCallback(async () => {
    const [listings, mine, orders, prices] = await Promise.all([
      api.listings(filter),
      api.myListings(),
      api.orders(),
      api.marketPrices(),
    ]);
    return { listings, mine, orders, prices };
  }, [api, filter]);
  const { offline, refresh } = usePoll(load, setMarket, onUnauthorized);

  const act = async (action: () => Promise<unknown>, done: string) => {
    const succeeded = await run(action, done);
    await refresh(); // 売り切れなどで断られたときも、最新の状態を見せる
    return succeeded;
  };

  if (!market) return <p role="status">{offline ? "市場に接続できません。再接続しています" : "市場を読み込んでいます"}</p>;

  return (
    <>
      {offline && <p role="alert">市場に接続できません。再接続しています</p>}
      <section>
        <h2>販売中の商品</h2>
        <label className="filter">
          品目
          <select value={filter} onChange={(event) => setFilter(event.target.value)}>
            <option value="">すべて</option>
            {items.map((item) => <option key={item} value={item}>{itemName(item)}</option>)}
          </select>
        </label>
        {market.listings.length === 0 ? <p>販売中の商品はありません</p> : (
          <ul className="rows">
            {market.listings.map((listing) => (
              <ListingRow
                key={listing.id}
                listing={listing}
                available={account?.available ?? 0}
                busy={busy}
                onBuy={(quantity) =>
                  act(
                    () => withKey(`order/${listing.id}/${quantity}`, (key) => api.placeOrder(listing.id, quantity, key)),
                    "注文を受け付けました。結果は「自分の注文」に表示します",
                  )}
              />
            ))}
          </ul>
        )}
      </section>
      <section>
        <h2>出品する</h2>
        <SellForm
          stocks={stocks.filter((s) => s.available > 0)}
          prices={market.prices}
          busy={busy}
          onSell={(item, unitPrice, quantity) =>
            act(
              () => withKey(`listing/${item}/${unitPrice}/${quantity}`, (key) => api.createListing(item, unitPrice, quantity, key)),
              "出品を受け付けました",
            )}
        />
      </section>
      <section>
        <h2>自分の出品</h2>
        <Recent
          entries={market.mine}
          active={(l) => l.status === "reserving" || l.status === "open" || l.status === "withdrawing"}
          empty="まだ出品していません"
        >
          {(l) => (
            <li key={l.id}>
              <span>
                {itemName(l.item)}
                <small>1個{formatMoney(l.unitPrice)}、残り{l.remaining.toLocaleString("ja-JP")}/{l.quantity.toLocaleString("ja-JP")}</small>
                <small>{listingStatus(l)}</small>
              </span>
              {l.status === "open" && (
                <button type="button" disabled={busy} onClick={() => act(() => api.withdraw(l.id), "取り下げを受け付けました")}>取り下げる</button>
              )}
            </li>
          )}
        </Recent>
      </section>
      <section>
        <h2>自分の注文</h2>
        <Recent entries={market.orders} active={(o) => o.status !== "completed" && o.status !== "cancelled"} empty="まだ注文していません">
          {(o) => (
            <li key={o.id}>
              <span>
                {itemName(o.item)} {o.quantity.toLocaleString("ja-JP")}個
                <small>{orderStatus(o)}</small>
              </span>
              <span>{formatMoney(o.total)}</span>
            </li>
          )}
        </Recent>
      </section>
      <section>
        <h2>市場価格</h2>
        {market.prices.length === 0 ? <p>まだ取引がありません</p> : (
          <table>
            <thead><tr><th scope="col">品目</th><th scope="col">直近</th><th scope="col">7日平均</th><th scope="col">取引数</th></tr></thead>
            <tbody>
              {market.prices.map((p) => (
                <tr key={p.item}>
                  <th scope="row">{itemName(p.item)}</th>
                  <td>{p.lastPrice.toLocaleString("ja-JP")}</td>
                  <td>{p.averagePrice?.toLocaleString("ja-JP") ?? "なし"}</td>
                  <td>{p.volume.toLocaleString("ja-JP")}</td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
        <p><small>単位はシード。平均と取引数は、ゲーム内の7日間の集計です</small></p>
      </section>
    </>
  );
}

type ListingRowProps = { listing: Listing; available: number; busy: boolean; onBuy: (quantity: number) => Promise<boolean> };

function ListingRow({ listing, available, busy, onBuy }: ListingRowProps) {
  const [text, setText] = useState("1");
  const quantity = parseAmount(text);
  const valid = quantity !== null && quantity <= listing.remaining;
  const total = valid ? listing.unitPrice * quantity : 0;
  const name = itemName(listing.item);

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    if (valid && (await onBuy(quantity))) setText("1");
  };

  return (
    <li>
      <span>
        {name}
        <small>1個{formatMoney(listing.unitPrice)}、残り{listing.remaining.toLocaleString("ja-JP")}</small>
        {!listing.mine && valid && <small>合計{formatMoney(total)}{total > available && "（残高が足りません）"}</small>}
      </span>
      {listing.mine ? <small>自分の出品</small> : (
        <form className="buy" onSubmit={submit}>
          <input
            type="number"
            aria-label={`${name}を買う数`}
            min={1}
            max={listing.remaining}
            required
            value={text}
            onChange={(event) => setText(event.target.value)}
          />
          <button type="submit" disabled={busy || !valid || total > available}>買う</button>
        </form>
      )}
    </li>
  );
}

type SellFormProps = {
  stocks: Stock[];
  prices: MarketPrice[];
  busy: boolean;
  onSell: (item: string, unitPrice: number, quantity: number) => Promise<boolean>;
};

function SellForm({ stocks, prices, busy, onSell }: SellFormProps) {
  const [item, setItem] = useState("");
  const [priceText, setPriceText] = useState("");
  const [quantityText, setQuantityText] = useState("");
  if (stocks.length === 0) return <p>出品できる在庫がありません</p>;

  // 選んだ品目の在庫がなくなっても、別の品目を黙って出品しない
  const stock = stocks.find((s) => s.item === item);
  const unitPrice = parseAmount(priceText);
  const quantity = parseAmount(quantityText);
  const market = prices.find((p) => p.item === item);
  const valid =
    stock !== undefined && unitPrice !== null && quantity !== null && quantity <= stock.available && Number.isSafeInteger(unitPrice * quantity);

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    if (valid && (await onSell(item, unitPrice, quantity))) setQuantityText("");
  };

  return (
    <form className="sell" onSubmit={submit}>
      <label>
        出品する品目
        <select value={stock ? item : ""} required onChange={(event) => setItem(event.target.value)}>
          <option value="">選んでください</option>
          {stocks.map((s) => (
            <option key={s.item} value={s.item}>{itemName(s.item)}（{s.available.toLocaleString("ja-JP")}個）</option>
          ))}
        </select>
      </label>
      <label>
        1個あたりの販売価格
        <input type="number" min={1} required value={priceText} onChange={(event) => setPriceText(event.target.value)} />
      </label>
      {market && <small>直近の市場価格は{formatMoney(market.lastPrice)}です</small>}
      <label>
        出品する数
        <input type="number" min={1} max={stock?.available} required value={quantityText} onChange={(event) => setQuantityText(event.target.value)} />
      </label>
      <button type="submit" disabled={busy || !valid}>{valid ? `合計${formatMoney(unitPrice * quantity)}で出品する` : "出品する"}</button>
    </form>
  );
}

const RECENT = 5;

type RecentProps<T> = { entries: T[]; active: (entry: T) => boolean; empty: string; children: (entry: T) => ReactNode };

/** 進行中のものをすべてと、終わったものを合わせて5件まで表示する。残りは求められたら表示する。 */
function Recent<T>({ entries, active, empty, children }: RecentProps<T>) {
  const [all, setAll] = useState(false);
  if (entries.length === 0) return <p>{empty}</p>;
  const current = entries.filter(active);
  const sorted = [...current, ...entries.filter((entry) => !active(entry))];
  const shown = all ? sorted : sorted.slice(0, Math.max(RECENT, current.length));
  return (
    <>
      <ul className="rows">{shown.map(children)}</ul>
      {shown.length < sorted.length && (
        <button type="button" className="plain" onClick={() => setAll(true)}>ほかの{sorted.length - shown.length}件も表示</button>
      )}
    </>
  );
}
