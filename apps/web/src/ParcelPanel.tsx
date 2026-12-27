import { useState } from "react";
import type { Crop, LandUse, Parcel, Stock } from "./api";
import { cropNames, fieldLook, formatMoney, formatRemaining, growth, itemName, landUseNames } from "./game";
import { ShopPanel, shopSummary } from "./ShopPanel";
import type { Town, useTown } from "./useTown";
import { WorkshopPanel, workshopSummary } from "./WorkshopPanel";

type Props = {
  town: Town;
  now: number;
  parcel: Parcel | undefined;
  onSelect: (id: string) => void;
  actions: Pick<
    ReturnType<typeof useTown>,
    | "busy" | "createField" | "plant" | "harvest" | "purchaseParcel"
    | "installWorkshop" | "startRun" | "installShop" | "placeDisplay" | "withdrawDisplay"
  >;
};

export function ParcelPanel({ town, now, parcel, onSelect, actions }: Props) {
  const mine = town.parcels.filter((p) => p.ownership === "mine");

  return (
    <>
      <section>
        <h2>{parcel?.ownership === "mine" ? "あなたの区画" : "区画"}</h2>
        {mine.length === 0 && <p>区画を準備しています</p>}
        {parcel?.ownership === "other" && <p>ほかのプレイヤーの区画です</p>}
        {parcel?.ownership === "none" && <Unowned key={parcel.id} town={town} parcel={parcel} actions={actions} />}
        {parcel?.ownership === "mine" && parcel.use === "business" && (
          <div className="facilities" key={parcel.id}>
            <section>
              <h3>加工場</h3>
              <WorkshopPanel town={town} now={now} parcel={parcel} actions={actions} />
            </section>
            <section>
              <h3>店舗</h3>
              <ShopPanel town={town} now={now} parcel={parcel} actions={actions} />
            </section>
          </div>
        )}
        {parcel?.ownership === "mine" && parcel.use !== "business" && <Farming town={town} now={now} parcel={parcel} actions={actions} />}
      </section>
      {(mine.length > 1 || (mine.length === 1 && parcel?.ownership !== "mine")) && (
        <section>
          <h2>自分の区画の一覧</h2>
          <ul className="parcels">
            {mine.map((p) => (
              <li key={p.id}>
                <button type="button" className="plain" aria-pressed={p.id === parcel?.id} onClick={() => onSelect(p.id)}>
                  <span>区画（{p.x}, {p.y}）</span>
                  <small>{summary(town, p, now)}</small>
                </button>
              </li>
            ))}
          </ul>
        </section>
      )}
      <section>
        <h2>在庫</h2>
        {town.stocks.length === 0 ? <p>まだ何もありません</p> : (
          <ul>
            {town.stocks.map((s) => (
              <li key={s.item}>
                <span>{itemName(s.item)}</span>
                <span>{s.available.toLocaleString("ja-JP")}{s.reserved > 0 && <small>（ほかに販売中 {s.reserved.toLocaleString("ja-JP")}）</small>}</span>
              </li>
            ))}
          </ul>
        )}
      </section>
    </>
  );
}

function summary(town: Town, parcel: Parcel, now: number): string {
  if (parcel.use === "business") return [workshopSummary(town, parcel, now), shopSummary(town, parcel)].filter(Boolean).join("、") || "商工業地";
  const planting = town.fields.find((f) => f.parcelId === parcel.id)?.planting;
  if (planting?.status === "growing") return `${cropNames[planting.crop]} ${formatRemaining(planting, now, town.gameTime.rate)}`;
  if (planting) return `${cropNames[planting.crop]} 準備中`;
  return fieldLook(town.fields.find((f) => f.parcelId === parcel.id), now) === "owned" ? "畑なし" : "何も植えていません";
}

const useNotes: Record<LandUse, string> = { farmland: "畑を作れます", business: "加工場と店舗を設置できます" };

type DetailProps = { town: Town; parcel: Parcel; actions: Props["actions"] };

function Unowned({ town, parcel, actions }: DetailProps) {
  const [use, setUse] = useState<LandUse>("farmland");
  if (parcel.terrain === "water") return <p>川です</p>;
  if (town.purchasing.includes(parcel.id)) return <p>購入の手続き中です</p>;
  if (parcel.price === null) return <p>今は購入できない区画です</p>;
  const short = !town.account || town.account.available < parcel.price;
  return (
    <>
      <p>運営が販売している区画です</p>
      <fieldset className="uses">
        <legend>用途（購入後は変えられません）</legend>
        {(Object.keys(useNotes) as LandUse[]).map((key) => (
          <label key={key}>
            <input type="radio" name="use" checked={use === key} onChange={() => setUse(key)} />
            <span>{landUseNames[key]}<small>{useNotes[key]}</small></span>
          </label>
        ))}
      </fieldset>
      <button type="button" disabled={actions.busy || short} onClick={() => actions.purchaseParcel(parcel.id, use)}>
        {landUseNames[use]}として{formatMoney(parcel.price)}で購入する
      </button>
      {town.account && short && <p><small>残高が足りません</small></p>}
    </>
  );
}

function Farming({ town, now, parcel, actions }: DetailProps & { now: number }) {
  const field = town.fields.find((f) => f.parcelId === parcel.id);
  if (!field) {
    return <button type="button" disabled={actions.busy} onClick={() => actions.createField(parcel.id)}>畑を作る</button>;
  }
  const { planting } = field;
  if (!planting) {
    return (
      <ul className="seeds">
        {town.crops.map((c) => (
          <li key={c.id}>
            <button type="button" disabled={actions.busy || seedsOf(town.stocks, c) === 0} onClick={() => actions.plant(field.id, c.id)}>
              {cropNames[c.id]}を植える
            </button>
            <small>種{seedsOf(town.stocks, c)}個、{c.growthDays}日で{c.produce}個</small>
          </li>
        ))}
      </ul>
    );
  }
  if (planting.status === "awaiting_seed") return <p>{cropNames[planting.crop]}の種を用意しています</p>;
  if (planting.status !== "growing") return null;
  return (
    <>
      <p>{cropNames[planting.crop]}: {formatRemaining(planting, now, town.gameTime.rate)}</p>
      <progress value={growth(planting, now)} aria-label="成長" />
      <button type="button" disabled={actions.busy || growth(planting, now) < 1} onClick={() => actions.harvest(planting.id)}>収穫する</button>
    </>
  );
}

/** 植えられる種の数。販売中の種は使えない。 */
function seedsOf(stocks: Stock[], crop: Crop): number {
  return stocks.find((s) => s.item === `${crop.id}_seed`)?.available ?? 0;
}
