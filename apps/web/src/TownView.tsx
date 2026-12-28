import { useEffect, useMemo, useState } from "react";
import type { Account, Api, Player } from "./api";
import { advance, facilitiesLook, fieldLook, formatGameTime, formatMoney, houseLook, neighborFacilities, neighborHouse } from "./game";
import { HistoryPanel } from "./HistoryPanel";
import { MarketPanel } from "./MarketPanel";
import { ParcelPanel } from "./ParcelPanel";
import { PopulationPanel } from "./PopulationPanel";
import { type Tile, TownMap } from "./TownMap";
import { type MapShop, walkerCount } from "./residents";
import { useTown } from "./useTown";

type Props = { api: Api; player: Player; onLogout: () => void; onUnauthorized: () => void };

const panels = { parcel: "区画", market: "市場", town: "街", history: "取引履歴" };
type Panel = keyof typeof panels;

export function TownView({ api, player, onLogout, onUnauthorized }: Props) {
  const actions = useTown(api, onUnauthorized);
  const { town, message, offline } = actions;
  const [selected, setSelected] = useState<string | null>(null);
  const [panel, setPanel] = useState<Panel>("parcel");
  const [clock, setClock] = useState(Date.now());

  useEffect(() => {
    const timer = setInterval(() => setClock(Date.now()), 1000);
    return () => clearInterval(timer);
  }, []);

  const now = town ? advance(town.gameTime, Math.max(0, clock - town.receivedAt)) : 0;
  const parcels = town?.parcels;
  // 自分の区画には自分のデータを、ほかのプレイヤーの区画には全員に見える様子を使う
  const others = new Map((parcels ?? []).filter((p) => p.ownership === "other").map((p) => [p.id, p]));
  // 時刻が進んでも、見た目が変わらなければ地図を描き直さない
  const looks = JSON.stringify([
    ...(town?.fields ?? []).map((f) => [f.parcelId, fieldLook(f, now), f.planting?.crop]),
    ...(town?.scenery?.fields ?? [])
      .filter((f) => others.has(f.parcelId))
      .map((f) => [f.parcelId, fieldLook({ planting: f.crop && f }, now), f.crop ?? undefined]),
  ]);
  const facilities = JSON.stringify(
    (town?.parcels ?? []).flatMap(({ id, ownership, use }) => {
      if (use !== "business") return [];
      if (ownership !== "mine") return town?.scenery ? [[id, neighborFacilities(town.scenery, id)]] : [];
      const workshop = town?.production?.workshops.find((w) => w.parcelId === id);
      const shop = town?.retail?.shops.find((s) => s.parcelId === id);
      return [[id, facilitiesLook(workshop, shop)]];
    }),
  );

  const houses = JSON.stringify(
    (town?.parcels ?? []).flatMap(({ id, ownership, use }) => {
      if (use !== "residential") return [];
      const look = ownership === "mine" ? houseLook(town?.housing?.houses.find((h) => h.parcelId === id)) : town?.scenery && neighborHouse(town.scenery, id);
      return look ? [[id, look]] : [];
    }),
  );

  const tiles = useMemo<Tile[]>(() => {
    const fields = new Map((JSON.parse(looks) as [string, Tile["look"], Tile["crop"]][]).map(([id, look, crop]) => [id, { look, crop }]));
    const businesses = new Map(JSON.parse(facilities) as [string, Tile["facilities"]][]);
    const homes = new Map(JSON.parse(houses) as [string, Tile["house"]][]);
    return (parcels ?? []).map(({ id, x, y, terrain, ownership, use, price, resale }) => {
      if (terrain === "water") return { id, x, y, look: "water" };
      if (ownership === "none") return { id, x, y, look: price === null ? "grass" : "sale" };
      const mine = ownership === "mine";
      const offered = price !== null || (resale?.askingPrice ?? null) !== null;
      if (use === "business") return { id, x, y, mine, offered, look: "business", facilities: businesses.get(id) };
      if (use === "residential") return { id, x, y, mine, offered, look: "residential", house: homes.get(id) };
      return { id, x, y, mine, offered, look: "owned", ...fields.get(id) };
    });
  }, [parcels, looks, facilities, houses]);

  // 店舗が見つからない間は、出入りする住民を描かないだけにする
  const sales = JSON.stringify([
    ...(town?.retail?.shops ?? []).flatMap(({ id, parcelId, status, displays }) => {
      const parcel = town?.parcels.find((p) => p.id === parcelId);
      if (!parcel || (status !== "paying" && status !== "ready")) return [];
      return [{ id, x: parcel.x, y: parcel.y, sold: Object.fromEntries(displays.map((d) => [d.id, d.quantity - d.remaining])) }];
    }),
    ...(town?.scenery?.shops ?? []).flatMap(({ parcelId, visits }) => {
      const parcel = others.get(parcelId);
      return parcel ? [{ id: parcelId, x: parcel.x, y: parcel.y, sold: { visits } }] : [];
    }),
  ]);
  const shops = useMemo(() => JSON.parse(sales) as MapShop[], [sales]);

  if (!town) return <p role="status">{offline ? "サーバーに接続できません。再接続しています" : "街を読み込んでいます"}</p>;

  const parcel = town.parcels.find((p) => p.id === selected) ?? town.parcels.find((p) => p.ownership === "mine");
  const show = (next: Panel) => {
    if (next !== panel) actions.clearMessage(); // 前の画面での操作の結果を残さない
    setPanel(next);
  };
  const select = (id: string) => {
    setSelected(id);
    show("parcel");
  };

  return (
    <div className="town">
      <header>
        <h1>Townseed</h1>
        <span>{formatGameTime(now)}</span>
        {town.population && <span>人口 {town.population.population.toLocaleString("ja-JP")}人</span>}
        <Balance account={town.account} />
        <span className="player">{player.displayName}</span>
        <button type="button" onClick={onLogout}>ログアウト</button>
      </header>
      <TownMap
        tiles={tiles}
        shops={shops}
        walkers={walkerCount(town.population?.population)}
        stage={town.scenery?.landscape.stage}
        selected={parcel?.id ?? null}
        onSelect={select}
      />
      <aside>
        <nav aria-label="表示の切り替え">
          {(Object.keys(panels) as Panel[]).map((key) => (
            <button key={key} type="button" aria-pressed={panel === key} onClick={() => show(key)}>{panels[key]}</button>
          ))}
        </nav>
        <p role="status" className="notice">{offline ? "サーバーに接続できません。再接続しています" : message}</p>
        <div className="panel" key={panel}>
          {panel === "parcel" && <ParcelPanel town={town} now={now} parcel={parcel} onSelect={select} actions={actions} />}
          {panel === "market" && (
            <MarketPanel api={api} stocks={town.stocks} account={town.account} onUnauthorized={onUnauthorized} actions={actions} />
          )}
          {panel === "town" && <PopulationPanel population={town.population} landscape={town.scenery?.landscape} />}
          {panel === "history" && <HistoryPanel api={api} account={town.account} onUnauthorized={onUnauthorized} />}
        </div>
      </aside>
    </div>
  );
}

function Balance({ account }: { account: Account | null | undefined }) {
  if (account === null) return <span>口座を準備しています</span>;
  if (!account) return <span>残高を取得できません</span>;
  return (
    <span>
      残高 {formatMoney(account.available)}
      {account.held > 0 && <small>（ほかに支払い手続き中 {formatMoney(account.held)}）</small>}
    </span>
  );
}
