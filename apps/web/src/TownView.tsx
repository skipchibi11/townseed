import { useEffect, useMemo, useState } from "react";
import type { Api, Player } from "./api";
import { advance, cropNames, fieldLook, formatGameTime, formatRemaining, growth, itemName } from "./game";
import { type Tile, TownMap } from "./TownMap";
import { useTown } from "./useTown";

type Props = { api: Api; player: Player; onLogout: () => void };

export function TownView({ api, player, onLogout }: Props) {
  const { town, message, offline, busy, createField, plant, harvest } = useTown(api, onLogout);
  const [selected, setSelected] = useState<string | null>(null);
  const [clock, setClock] = useState(Date.now());

  useEffect(() => {
    const timer = setInterval(() => setClock(Date.now()), 1000);
    return () => clearInterval(timer);
  }, []);

  const now = town ? advance(town.gameTime, Math.max(0, clock - town.receivedAt)) : 0;
  const mine = town?.parcels.find((p) => p.ownership === "mine");
  const look = fieldLook(town?.field, now);
  const crop = town?.field?.planting?.crop;
  const parcels = town?.parcels;

  const tiles = useMemo<Tile[]>(
    () =>
      (parcels ?? []).map((p) => {
        const { id, x, y } = p;
        if (p.terrain === "water") return { id, x, y, look: "water" };
        if (p.ownership === "mine") return { id, x, y, look, crop };
        return { id, x, y, look: p.ownership === "other" ? "other" : "grass" };
      }),
    [parcels, look, crop],
  );

  if (!town) return <p role="status">{offline ? "サーバーに接続できません。再接続しています" : "街を読み込んでいます"}</p>;

  const parcel = town.parcels.find((p) => p.id === (selected ?? mine?.id));
  const { field } = town;
  const planting = field?.planting;
  const seedsOf = (id: string) => town.stocks.find((s) => s.item === `${id}_seed`)?.onHand ?? 0;

  return (
    <div className="town">
      <header>
        <h1>Townseed</h1>
        <span>{formatGameTime(now)}</span>
        <span className="player">{player.displayName}</span>
        <button type="button" onClick={onLogout}>ログアウト</button>
      </header>
      <TownMap tiles={tiles} selected={parcel?.id ?? null} onSelect={setSelected} />
      <aside>
        <section>
          <h2>{parcel?.ownership === "mine" ? "あなたの区画" : "区画"}</h2>
          {!mine && <p>区画を準備しています</p>}
          {parcel?.ownership === "other" && <p>ほかのプレイヤーの区画です</p>}
          {parcel?.ownership === "none" && <p>{parcel.terrain === "water" ? "川です" : "所有者のいない区画です"}</p>}
          {parcel?.ownership !== "mine" && mine && (
            <button type="button" onClick={() => setSelected(mine.id)}>自分の区画を見る</button>
          )}
          {parcel?.ownership === "mine" && !field && (
            <button type="button" disabled={busy} onClick={() => createField(parcel.id)}>畑を作る</button>
          )}
          {parcel?.ownership === "mine" && field && !planting && (
            <ul className="seeds">
              {town.crops.map((c) => (
                <li key={c.id}>
                  <button type="button" disabled={busy || seedsOf(c.id) === 0} onClick={() => plant(field.id, c.id)}>
                    {cropNames[c.id]}を植える
                  </button>
                  <small>種{seedsOf(c.id)}個、{c.growthDays}日で{c.produce}個</small>
                </li>
              ))}
            </ul>
          )}
          {parcel?.ownership === "mine" && planting?.status === "awaiting_seed" && <p>{cropNames[planting.crop]}の種を用意しています</p>}
          {parcel?.ownership === "mine" && planting?.status === "growing" && (
            <>
              <p>{cropNames[planting.crop]}: {formatRemaining(planting, now, town.gameTime.rate)}</p>
              <progress value={growth(planting, now)} aria-label="成長" />
              <button type="button" disabled={busy || growth(planting, now) < 1} onClick={() => harvest(planting.id)}>収穫する</button>
            </>
          )}
        </section>
        <section>
          <h2>在庫</h2>
          {town.stocks.length === 0 ? <p>まだ何もありません</p> : (
            <ul>
              {town.stocks.map((s) => (
                <li key={s.item}><span>{itemName(s.item)}</span><span>{s.onHand}</span></li>
              ))}
            </ul>
          )}
        </section>
        <p role="status">{offline ? "サーバーに接続できません。再接続しています" : message}</p>
      </aside>
    </div>
  );
}
