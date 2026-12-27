import { type FormEvent, useState } from "react";
import type { Parcel, Recipe, Run, Workshop } from "./api";
import { formatDuration, formatMoney, itemName, parseAmount, progress } from "./game";
import type { Town, useTown } from "./useTown";

const MAX_BATCHES = 10;

type Actions = Pick<ReturnType<typeof useTown>, "busy" | "installWorkshop" | "startRun">;
type Props = { town: Town; now: number; parcel: Parcel; actions: Actions };

/** 商工業地の加工場。設置、製造の開始、進み具合を表示する。 */
export function WorkshopPanel({ town, now, parcel, actions }: Props) {
  if (!town.production) return <p>加工場の情報を取得できません</p>;
  const { price, workshops, recipes } = town.production;
  const workshop = workshops.find((w) => w.parcelId === parcel.id);

  if (!workshop || workshop.status === "cancelled") {
    const short = !town.account || town.account.available < price;
    return (
      <>
        {workshop && <p>代金を確保できず、加工場を設置できませんでした</p>}
        <p>加工場を置くと、作物から加工品を作れます。店舗は、まだ設置できません</p>
        <button type="button" disabled={actions.busy || short} onClick={() => actions.installWorkshop(parcel.id)}>
          {formatMoney(price)}で加工場を設置する
        </button>
        {town.account && short && <p><small>残高が足りません</small></p>}
      </>
    );
  }
  if (workshop.status === "pending") return <p>加工場の設置の手続き中です</p>;
  const { run } = workshop;
  if (run && isActive(run)) return <Running run={run} now={now} rate={town.gameTime.rate} />;
  return (
    <>
      {run?.status === "completed" && <p>{itemName(run.recipe)}{run.output}個が完成し、在庫に入りました</p>}
      {run?.status === "rejected" && <p>材料が足りず、{itemName(run.recipe)}の製造を始められませんでした</p>}
      <StartForm town={town} workshop={workshop} recipes={recipes} actions={actions} />
    </>
  );
}

const isActive = (run: Run) => run.status === "awaiting_materials" || run.status === "in_progress" || run.status === "storing";

/** 区画の一覧に出す、加工場の状態。 */
export function workshopSummary(town: Town, parcel: Parcel, now: number): string {
  const workshop = town.production?.workshops.find((w) => w.parcelId === parcel.id);
  if (!town.production) return "商工業地";
  if (!workshop || workshop.status === "cancelled") return "設備なし";
  if (workshop.status === "pending") return "加工場を設置中";
  if (!workshop.run || !isActive(workshop.run)) return "加工場は空いています";
  return `${itemName(workshop.run.recipe)} ${remaining(workshop.run, now, town.gameTime.rate)}`;
}

function remaining(run: Run, now: number, rate: number): string {
  if (run.status === "awaiting_materials" || run.completesAt === null) return "材料を確認しています";
  if (run.status === "storing" || run.completesAt <= now) return "まもなく在庫に入ります";
  return `あと${formatDuration(run.completesAt - now, rate)}`;
}

function Running({ run, now, rate }: { run: Run; now: number; rate: number }) {
  return (
    <>
      <p>{itemName(run.recipe)}{run.output}個: {remaining(run, now, rate)}</p>
      <progress value={progress(run.startedAt, run.completesAt, now)} aria-label="製造の進み具合" />
    </>
  );
}

function StartForm({ town, workshop, recipes, actions }: { town: Town; workshop: Workshop; recipes: Recipe[]; actions: Actions }) {
  const [selected, setSelected] = useState("");
  const [batchesText, setBatchesText] = useState("1");
  const recipe = recipes.find((r) => r.id === selected) ?? recipes[0];
  if (!recipe) return null;
  const entered = parseAmount(batchesText);
  const batches = entered !== null && entered <= MAX_BATCHES ? entered : null;
  const materials = recipe.ingredients.map(({ item, quantity }) => ({
    item,
    needed: quantity * (batches ?? 1),
    available: town.stocks.find((s) => s.item === item)?.available ?? 0,
  }));
  const short = materials.some((m) => m.available < m.needed);

  const submit = (event: FormEvent) => {
    event.preventDefault();
    if (batches !== null) void actions.startRun(workshop.id, recipe.id, batches);
  };

  return (
    <form className="sell" onSubmit={submit}>
      <label>
        作る物
        <select value={recipe.id} onChange={(event) => setSelected(event.target.value)}>
          {recipes.map((r) => <option key={r.id} value={r.id}>{itemName(r.id)}</option>)}
        </select>
      </label>
      <label>
        まとめて作る回数（1〜{MAX_BATCHES}）
        <input type="number" min={1} max={MAX_BATCHES} required value={batchesText} onChange={(event) => setBatchesText(event.target.value)} />
      </label>
      <ul aria-label="材料">
        {materials.map((m) => (
          <li key={m.item}>
            <span>{itemName(m.item)} {m.needed}個</span>
            <small>使える数 {m.available.toLocaleString("ja-JP")}個</small>
          </li>
        ))}
      </ul>
      <p>{recipe.output * (batches ?? 1)}個を{formatDuration(recipe.days * (batches ?? 1) * 24 * 60 * 60, town.gameTime.rate)}で作ります。途中で取り消せません</p>
      <button type="submit" disabled={actions.busy || batches === null || short}>{short ? "材料が足りません" : "製造を始める"}</button>
    </form>
  );
}
