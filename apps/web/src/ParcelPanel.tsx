import { useState } from "react";
import type { Crop, LandUse, Parcel, Scenery, Stock } from "./api";
import { cropNames, fieldLook, formatDuration, formatMoney, formatRemaining, growth, itemName, landUseNames, neighborFacilities, neighborHouse } from "./game";
import { HousePanel, houseSummary } from "./HousePanel";
import { ShopPanel, shopSummary } from "./ShopPanel";
import { SellPanel } from "./SellPanel";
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
    | "offerParcel" | "withdrawParcel" | "sellToOperator"
    | "installWorkshop" | "startRun" | "installShop" | "placeDisplay" | "withdrawDisplay" | "buildHouse"
  >;
};

export function ParcelPanel({ town, now, parcel, onSelect, actions }: Props) {
  const mine = town.parcels.filter((p) => p.ownership === "mine");

  return (
    <>
      <section>
        <h2>{parcel?.ownership === "mine" ? "あなたの区画" : "区画"}</h2>
        {mine.length === 0 && <p>区画を準備しています</p>}
        {parcel?.ownership === "other" && (
          <>
            <Neighbor town={town} now={now} parcel={parcel} />
            <Offered town={town} parcel={parcel} actions={actions} />
          </>
        )}
        {parcel?.ownership === "none" && <Unowned key={parcel.id} town={town} parcel={parcel} actions={actions} />}
        {parcel?.ownership === "mine" && parcel.use === "business" && (
          <div className="facilities" key={parcel.id}>
            <section>
              <h3>加工場</h3>
              <WorkshopPanel town={town} now={now} parcel={parcel} actions={actions} />
            </section>
            <section>
              <h3>店舗</h3>
              <ShopPanel town={town} parcel={parcel} actions={actions} />
            </section>
          </div>
        )}
        {parcel?.ownership === "mine" && parcel.use === "residential" && <HousePanel town={town} now={now} parcel={parcel} actions={actions} />}
        {parcel?.ownership === "mine" && parcel.use === "farmland" && <Farming town={town} now={now} parcel={parcel} actions={actions} />}
      </section>
      {parcel && parcel.terrain !== "water" && <LandPrices parcel={parcel} />}
      {parcel?.ownership === "mine" && (
        <section key={`sell-${parcel.id}`}>
          <h2>土地の売却</h2>
          <SellPanel parcel={parcel} actions={actions} />
        </section>
      )}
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

/** 場所の良さの目安と、直近の売買価格。 */
function LandPrices({ parcel: { referencePrice, lastSalePrice } }: { parcel: Parcel }) {
  return (
    <section>
      <h2>土地の価格</h2>
      <ul>
        <li><span>参考地価</span><span>{referencePrice === null ? "計算中" : formatMoney(referencePrice)}</span></li>
        <li><span>直近の売買価格</span><span>{lastSalePrice === null ? "なし" : formatMoney(lastSalePrice)}</span></li>
      </ul>
      <p><small>参考地価は場所の良さの目安です。周りの加工場、店舗、住宅、川、街の景観で決まり、1日に1回変わります</small></p>
    </section>
  );
}

function summary(town: Town, parcel: Parcel, now: number): string {
  if (parcel.use === "business") return [workshopSummary(town, parcel, now), shopSummary(town, parcel)].filter(Boolean).join("、") || "商工業地";
  if (parcel.use === "residential") return houseSummary(town, parcel, now);
  const planting = town.fields.find((f) => f.parcelId === parcel.id)?.planting;
  if (planting?.status === "growing") return `${cropNames[planting.crop]} ${formatRemaining(planting, now, town.gameTime.rate)}`;
  if (planting) return `${cropNames[planting.crop]} 準備中`;
  return fieldLook(town.fields.find((f) => f.parcelId === parcel.id), now) === "owned" ? "畑なし" : "何も植えていません";
}

/** ほかのプレイヤーの区画の、外から見える様子。 */
function Neighbor({ town, now, parcel }: { town: Town; now: number; parcel: Parcel }) {
  return (
    <>
      <p>ほかのプレイヤーの{parcel.use ? landUseNames[parcel.use] : "区画"}です</p>
      {town.scenery ? neighborNotes(town.scenery, parcel, now).map((note) => <p key={note}>{note}</p>) : <p>今の様子を取得できません</p>}
    </>
  );
}

function neighborNotes(scenery: Scenery, parcel: Parcel, now: number): string[] {
  if (parcel.use === "business") {
    const { workshop, shop } = neighborFacilities(scenery, parcel.id);
    const notes = [
      workshop && (workshop === "working" ? "加工場で製造しています" : "加工場があります"),
      shop && (shop === "stocked" ? "店舗に商品が並んでいます" : "店舗があります。棚は空です"),
    ].filter((note) => note !== undefined);
    return notes.length > 0 ? notes : ["まだ何もありません"];
  }
  if (parcel.use === "residential") {
    const house = neighborHouse(scenery, parcel.id);
    if (!house) return ["まだ何もありません"];
    return [house === "completed" ? "住宅が建っています" : "住宅を建てています"];
  }
  const field = scenery.fields.find((f) => f.parcelId === parcel.id);
  if (!field) return ["まだ畑はありません"];
  if (!field.crop) return ["畑には何も植わっていません"];
  return [`${cropNames[field.crop]}が${growth(field, now) < 1 ? "育っています" : "実っています"}`];
}

const useNotes: Record<LandUse, string> = { farmland: "畑を作れます", business: "加工場と店舗を設置できます", residential: "住宅を建てて家賃を受け取れます" };
const facilityNames: Record<LandUse, string> = { farmland: "畑", business: "加工場と店舗", residential: "住宅" };

type DetailProps = { town: Town; parcel: Parcel; actions: Props["actions"] };

/** 今は購入できない理由。なければnull。口座の準備中は、理由を空にする。 */
function purchaseObstacle({ account, holdings }: Town, price: number): string | null {
  if (holdings.purchased >= holdings.limit) return `購入した区画は、1人${holdings.limit}区画まで持てます`;
  if (!account) return "";
  return account.available < price ? "残高が足りません" : null;
}

function Unowned({ town, parcel, actions }: DetailProps) {
  const [use, setUse] = useState<LandUse>("farmland");
  if (parcel.terrain === "water") return <p>川です</p>;
  if (town.purchasing.includes(parcel.id)) return <p>購入の手続き中です</p>;
  if (parcel.price === null) return <p>今は購入できない区画です</p>;
  const obstacle = purchaseObstacle(town, parcel.price);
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
      <button type="button" disabled={actions.busy || obstacle !== null} onClick={() => actions.purchaseParcel(parcel.id, { use })}>
        {landUseNames[use]}として{formatMoney(parcel.price)}で購入する
      </button>
      <p><small>{obstacle || `購入した区画 ${town.holdings.purchased}/${town.holdings.limit}`}</small></p>
    </>
  );
}

/** 売り出し中の、ほかのプレイヤーの区画を買う。 */
function Offered({ town, parcel, actions }: DetailProps) {
  if (town.purchasing.includes(parcel.id)) return <p>購入の手続き中です</p>;
  const { price } = parcel;
  if (price === null) return null;
  const obstacle = purchaseObstacle(town, price);
  return (
    <>
      <p>所有者が売り出しています。今ある{facilityNames[parcel.use ?? "farmland"]}も一緒に受け取れます。使用中の間は買えません</p>
      <button type="button" disabled={actions.busy || obstacle !== null} onClick={() => actions.purchaseParcel(parcel.id, { price })}>
        {formatMoney(price)}で購入する
      </button>
      <p><small>{obstacle || `購入した区画 ${town.holdings.purchased}/${town.holdings.limit}`}</small></p>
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
            <small>種{seedsOf(town.stocks, c)}個、{formatDuration(c.growthSeconds, town.gameTime.rate)}で{c.produce}個</small>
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
