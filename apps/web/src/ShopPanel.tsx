import { type FormEvent, useState } from "react";
import type { Display, Parcel, Retail, Shop } from "./api";
import { DAY, formatDuration, formatMoney, itemName, parseAmount } from "./game";
import type { Town, useTown } from "./useTown";

type Actions = Pick<ReturnType<typeof useTown>, "busy" | "installShop" | "placeDisplay" | "withdrawDisplay">;
type Props = { town: Town; now: number; parcel: Parcel; actions: Actions };

/** 店舗。設置、棚への陳列、売れ行きを表示する。 */
export function ShopPanel({ town, now, parcel, actions }: Props) {
  const [editing, setEditing] = useState<number | null>(null);
  const { retail } = town;
  if (!retail) return <p>店舗の情報を取得できません</p>;
  const shop = retail.shops.find((s) => s.parcelId === parcel.id);

  if (!shop || shop.status === "cancelled") {
    const short = !town.account || town.account.available < retail.price;
    return (
      <>
        {shop && <p>代金を確保できず、店舗を設置できませんでした</p>}
        <p>店舗を置くと、街の客に加工品を自動で売れます</p>
        <button type="button" disabled={actions.busy || short} onClick={() => actions.installShop(parcel.id)}>
          {formatMoney(retail.price)}で店舗を設置する
        </button>
        {town.account && short && <p><small>残高が足りません</small></p>}
      </>
    );
  }
  if (shop.status === "pending") return <p>店舗の設置の手続き中です</p>;
  return (
    <>
      <p>
        <small>
          街の客は、ゲーム内で日付が変わると、棚ごとに{retail.dailyDemand}個まで買います。次は{formatDuration(DAY - (now % DAY), town.gameTime.rate)}後です
        </small>
      </p>
      <ul className="rows shelves">
        {Array.from({ length: retail.shelves }, (_, i) => i + 1).map((shelf) => {
          const display = shop.displays.find((d) => d.shelf === shelf);
          return (
            <li key={shelf} aria-label={`棚${shelf}`}>
              <div>
                <span>棚{shelf}<small>{display ? displayStatus(display) : "空いています"}</small></span>
                {display?.status === "open" && (
                  <button type="button" disabled={actions.busy} onClick={() => actions.withdrawDisplay(display.id)}>棚{shelf}を取り下げる</button>
                )}
                {!(display && isActive(display)) && editing !== shelf && (
                  <button type="button" onClick={() => setEditing(shelf)}>棚{shelf}に並べる</button>
                )}
              </div>
              {!(display && isActive(display)) && editing === shelf && (
                <PlaceForm town={town} retail={retail} shop={shop} shelf={shelf} actions={actions} onDone={() => setEditing(null)} />
              )}
            </li>
          );
        })}
      </ul>
    </>
  );
}

const isActive = ({ status }: Display) => status === "reserving" || status === "open" || status === "withdrawing";

function displayStatus({ status, item, unitPrice, quantity, remaining }: Display): string {
  const sold = quantity - remaining;
  const name = itemName(item);
  switch (status) {
    case "reserving":
      return `${name}${quantity}個の在庫を確認しています`;
    case "open":
      return `${name} 1個${formatMoney(unitPrice)}、残り${remaining}個（${sold}個売れました）`;
    case "withdrawing":
      return `${name}を取り下げています`;
    case "withdrawn":
      return `空いています。${name}は${sold}個売れ、残りを在庫に戻しました`;
    case "sold_out":
      return `空いています。${name}${quantity}個が完売しました`;
    case "rejected":
      return `空いています。在庫が足りず、${name}を並べられませんでした`;
  }
}

/** 区画の一覧に出す、店舗の状態。なければ空になる。 */
export function shopSummary({ retail }: Town, parcel: Parcel): string {
  const shop = retail?.shops.find((s) => s.parcelId === parcel.id);
  if (!retail || !shop || shop.status === "cancelled") return "";
  if (shop.status === "pending") return "店舗を設置中";
  return `棚は${shop.displays.filter(isActive).length}/${retail.shelves}を使用中`;
}

type FormProps = { town: Town; retail: Retail; shop: Shop; shelf: number; actions: Actions; onDone: () => void };

function PlaceForm({ town, retail, shop, shelf, actions, onDone }: FormProps) {
  const [selected, setSelected] = useState("");
  const [priceText, setPriceText] = useState<string | null>(null);
  const [quantityText, setQuantityText] = useState<string | null>(null);
  const choices = retail.goods.flatMap((g) => {
    const available = town.stocks.find((s) => s.item === g.item)?.available ?? 0;
    return available > 0 ? [{ ...g, available }] : [];
  });
  const goods = choices.find((g) => g.item === selected) ?? choices[0];
  if (!goods) return <p>並べられる加工品が在庫にありません</p>;
  const price = parseAmount(priceText ?? String(goods.basePrice));
  const quantity = parseAmount(quantityText ?? String(goods.available));
  const valid = price !== null && price <= goods.basePrice && quantity !== null && quantity <= goods.available;

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    if (valid && (await actions.placeDisplay(shop.id, { shelf, item: goods.item, unitPrice: price, quantity }))) onDone();
  };

  return (
    <form className="sell" onSubmit={submit}>
      <label>
        並べる物
        <select
          value={goods.item}
          onChange={(event) => {
            setSelected(event.target.value);
            setPriceText(null);
            setQuantityText(null);
          }}
        >
          {choices.map((g) => <option key={g.item} value={g.item}>{itemName(g.item)}（{g.available.toLocaleString("ja-JP")}個）</option>)}
        </select>
      </label>
      <label>
        1個の価格（{formatMoney(goods.basePrice)}まで）
        <input type="number" min={1} max={goods.basePrice} required value={priceText ?? goods.basePrice} onChange={(event) => setPriceText(event.target.value)} />
      </label>
      <label>
        並べる数（{goods.available.toLocaleString("ja-JP")}個まで）
        <input type="number" min={1} max={goods.available} required value={quantityText ?? goods.available} onChange={(event) => setQuantityText(event.target.value)} />
      </label>
      <button type="submit" disabled={actions.busy || !valid}>並べる</button>
    </form>
  );
}
