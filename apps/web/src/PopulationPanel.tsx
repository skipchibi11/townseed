import type { Population } from "./api";
import { itemName } from "./game";

/** 街の人口、満足度、需要。 */
export function PopulationPanel({ population: town }: { population: Population | undefined }) {
  if (!town) return <section><h2>街の人口</h2><p>人口の情報を取得できません</p></section>;
  const count = (n: number) => n.toLocaleString("ja-JP");
  return (
    <>
      <section>
        <h2>街の人口</h2>
        <p>{count(town.population)}人（上限{count(town.limit)}人）</p>
        <p><small>所有者のいる区画が1つ増えるごとに、上限が5人増えます</small></p>
      </section>
      <section>
        <h2>前の日の満足度</h2>
        {town.satisfaction === null ? <p>まだ買い物の記録がありません</p> : (
          <>
            <p>{town.satisfaction}%</p>
            <progress value={town.satisfaction} max={100} aria-label="満足度" />
          </>
        )}
        <p><small>欲しい物のうち、買えた割合です。60%以上なら人口が増え、30%未満なら減ります</small></p>
      </section>
      <section>
        <h2>住民が今日欲しい物</h2>
        <p><small>1日のうち少しずつ、街の店舗の安い棚から順に買います</small></p>
        <ul>
          {town.demands.map(({ item, quantity }) => <li key={item}><span>{itemName(item)}</span><span>{count(quantity)}個</span></li>)}
        </ul>
      </section>
    </>
  );
}
