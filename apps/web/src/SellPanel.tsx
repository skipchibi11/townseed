import { type FormEvent, useState } from "react";
import type { LandUse, Parcel } from "./api";
import { formatMoney, parseAmount } from "./game";
import type { useTown } from "./useTown";

/** 売れない間の条件と、区画と一緒に渡す物。 */
const saleNotes: Record<LandUse, { until: string; facilities: string }> = {
  farmland: { until: "栽培中は売れません", facilities: "畑" },
  business: { until: "製造中か、棚に商品がある間は売れません", facilities: "加工場と店舗" },
  residential: { until: "建築中は売れません", facilities: "住宅" },
};

type Props = {
  parcel: Parcel;
  actions: Pick<ReturnType<typeof useTown>, "busy" | "offerParcel" | "withdrawParcel" | "sellToOperator">;
};

/** 自分の区画を、ほかのプレイヤーか運営に売る。 */
export function SellPanel({ parcel, actions }: Props) {
  const [priceText, setPriceText] = useState("");
  const [confirming, setConfirming] = useState(false);
  const { resale, use } = parcel;
  if (!resale) return <p><small>最初にもらった区画は売れません</small></p>;
  if (resale.inProgress) return <p>売買の手続き中です。終わるまで、この区画は使えません</p>;

  const { askingPrice, buybackPrice } = resale;
  const price = parseAmount(priceText);
  const { until, facilities } = saleNotes[use ?? "farmland"];
  const submit = async (event: FormEvent) => {
    event.preventDefault();
    if (price !== null && (await actions.offerParcel(parcel.id, price))) setPriceText("");
  };

  return (
    <>
      <p><small>{until}。{facilities}も一緒に渡します</small></p>
      {askingPrice !== null && (
        <p>
          {formatMoney(askingPrice)}で売り出しています
          <button type="button" disabled={actions.busy} onClick={() => actions.withdrawParcel(parcel.id)}>売り出しをやめる</button>
        </p>
      )}
      <form className="sell" onSubmit={submit}>
        <label>
          売り出し価格（シード）
          <input type="number" min={1} required value={priceText} onChange={(event) => setPriceText(event.target.value)} />
        </label>
        <button type="submit" disabled={actions.busy || price === null}>{askingPrice === null ? "売り出す" : "価格を変える"}</button>
      </form>
      {confirming ? (
        <div role="group" aria-label="運営への売却の確認">
          <p>{formatMoney(buybackPrice)}で運営に売ります。{facilities}はなくなり、元に戻せません</p>
          <button type="button" disabled={actions.busy} onClick={() => actions.sellToOperator(parcel.id)}>売却する</button>{" "}
          <button type="button" onClick={() => setConfirming(false)}>やめる</button>
        </div>
      ) : (
        <button type="button" onClick={() => setConfirming(true)}>運営に{formatMoney(buybackPrice)}で売る</button>
      )}
    </>
  );
}
