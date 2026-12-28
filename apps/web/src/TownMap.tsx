import { useEffect, useRef } from "react";
import type { CropId } from "./api";
import type { Facilities, TileLook } from "./game";
import type { MapShop } from "./residents";
import type { TownScene } from "./TownScene";

/** mineは、自分の区画か。 */
export type Tile = { id: string; x: number; y: number; look: TileLook; mine?: boolean; crop?: CropId; facilities?: Facilities };

type Props = { tiles: Tile[]; shops: MapShop[]; selected: string | null; onSelect: (id: string) => void };

/** ReactとPhaserの橋渡し。表示内容はpropsだけで決まる。 */
export function TownMap({ tiles, shops, selected, onSelect }: Props) {
  const container = useRef<HTMLDivElement>(null);
  const scene = useRef<TownScene | null>(null);
  const current = useRef({ tiles, shops, selected, onSelect });
  current.current = { tiles, shops, selected, onSelect };

  useEffect(() => {
    let disposed = false;
    let destroy = () => {};
    void import("./TownScene").then(({ startTown }) => {
      if (disposed || !container.current) return;
      destroy = startTown(container.current, (id) => current.current.onSelect(id), (ready) => {
        scene.current = ready;
        ready.show(current.current.tiles, current.current.selected, current.current.shops);
      });
    });
    return () => {
      disposed = true;
      scene.current = null;
      destroy();
    };
  }, []);

  useEffect(() => scene.current?.show(tiles, selected, shops), [tiles, selected, shops]);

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
