import type { House, Parcel } from "./api";
import { formatDuration, formatMoney, progress } from "./game";
import type { Town, useTown } from "./useTown";

type Actions = Pick<ReturnType<typeof useTown>, "busy" | "buildHouse">;
type Props = { town: Town; now: number; parcel: Parcel; actions: Actions };

/** 住宅。建築、進み具合、入居の状況を表示する。 */
export function HousePanel({ town, now, parcel, actions }: Props) {
  if (!town.housing) return <p>住宅の情報を取得できません</p>;
  const { price, seconds, rent, residentsPerHouse, houses } = town.housing;
  const house = houses.find((h) => h.parcelId === parcel.id);
  const { rate } = town.gameTime;

  if (!house || house.status === "cancelled") {
    const short = !town.account || town.account.available < price;
    return (
      <>
        {house && <p>代金を確保できず、住宅を建てられませんでした</p>}
        <p>住宅が完成すると、人口の上限が{residentsPerHouse}人増えます。住民が住んだ日には、{formatMoney(rent)}の家賃を受け取れます</p>
        <button type="button" disabled={actions.busy || short} onClick={() => actions.buildHouse(parcel.id)}>
          {formatMoney(price)}で住宅を建てる
        </button>
        <p><small>{town.account && short ? "残高が足りません" : `完成まで${formatDuration(seconds, rate)}かかります。途中で取り消せません`}</small></p>
      </>
    );
  }
  if (house.status === "pending") return <p>住宅の建築の手続き中です</p>;
  if (house.status === "building") {
    return (
      <>
        <p>住宅を建てています: {remaining(house, now, rate)}</p>
        <progress value={progress(house.startedAt, house.completesAt, now)} aria-label="建築の進み具合" />
      </>
    );
  }
  return house.occupied ? (
    <>
      <p>住民が住んでいます</p>
      <p><small>1日に{formatMoney(rent)}の家賃を受け取れます。住民の残高が足りない日は受け取れません</small></p>
    </>
  ) : (
    <>
      <p>空き家です</p>
      <p><small>空き家の家賃は受け取れません。住民は{residentsPerHouse}人ごとに1軒ずつ、参考地価の高い家から住みます。住む家は1日に1回決まります</small></p>
    </>
  );
}

function remaining({ completesAt }: House, now: number, rate: number): string {
  return completesAt === null || completesAt <= now ? "まもなく完成します" : `あと${formatDuration(completesAt - now, rate)}`;
}

/** 区画の一覧に出す、住宅の状態。 */
export function houseSummary(town: Town, parcel: Parcel, now: number): string {
  const house = town.housing?.houses.find((h) => h.parcelId === parcel.id);
  if (!town.housing) return "住宅地";
  if (!house || house.status === "cancelled") return "住宅なし";
  if (house.status === "pending") return "住宅の手続き中";
  if (house.status === "building") return `住宅を建築中 ${remaining(house, now, town.gameTime.rate)}`;
  return house.occupied ? "住民が住んでいます" : "空き家";
}
