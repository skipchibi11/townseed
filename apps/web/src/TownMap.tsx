import { useEffect, useRef } from "react";
import type { CropId, Stage } from "./api";
import type { Facilities, HouseLook, TileLook } from "./game";
import type { MapShop } from "./residents";
import type { TownScene } from "./TownScene";

/** mineは、自分の区画か。 */
/** offeredは、所有者が売り出しているか。 */
export type Tile = { id: string; x: number; y: number; look: TileLook; mine?: boolean; offered?: boolean; crop?: CropId; facilities?: Facilities; house?: HouseLook };

/** walkersは、道を歩く住民の数。stageは、道の景観の段階。取得できない間はundefined。 */
type Props = { tiles: Tile[]; shops: MapShop[]; walkers: number; stage: Stage | undefined; selected: string | null; onSelect: (id: string) => void };

/** ReactとPhaserの橋渡し。表示内容はpropsだけで決まる。 */
export function TownMap({ tiles, shops, walkers, stage, selected, onSelect }: Props) {
  const container = useRef<HTMLDivElement>(null);
  const scene = useRef<TownScene | null>(null);
  const current = useRef({ tiles, shops, walkers, stage, selected, onSelect });
  current.current = { tiles, shops, walkers, stage, selected, onSelect };

  useEffect(() => {
    let disposed = false;
    let destroy = () => {};
    void import("./TownScene").then(({ startTown }) => {
      if (disposed || !container.current) return;
      destroy = startTown(container.current, (id) => current.current.onSelect(id), (ready) => {
        scene.current = ready;
        ready.show(current.current.tiles, current.current.selected, current.current.shops, current.current.walkers, current.current.stage);
      });
    });
    return () => {
      disposed = true;
      scene.current = null;
      destroy();
    };
  }, []);

  useEffect(() => scene.current?.show(tiles, selected, shops, walkers, stage), [tiles, selected, shops, walkers, stage]);

  return (
    <div className="map">
      <div ref={container} className="canvas" role="img" aria-label="街の地図" />
      <div className="zoom">
        <button type="button" aria-label="拡大" onClick={() => scene.current?.zoomBy(1)}>＋</button>
        <button type="button" aria-label="縮小" onClick={() => scene.current?.zoomBy(-1)}>－</button>
      </div>
    </div>
  );
}
