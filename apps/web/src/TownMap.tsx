import { useEffect, useRef } from "react";
import type { CropId } from "./api";
import type { TileLook } from "./game";
import type { TownScene } from "./TownScene";

export type Tile = { id: string; x: number; y: number; look: TileLook; crop?: CropId };

type Props = { tiles: Tile[]; selected: string | null; onSelect: (id: string) => void };

/** ReactとPhaserの橋渡し。表示内容はpropsだけで決まる。 */
export function TownMap({ tiles, selected, onSelect }: Props) {
  const container = useRef<HTMLDivElement>(null);
  const scene = useRef<TownScene | null>(null);
  const current = useRef({ tiles, selected, onSelect });
  current.current = { tiles, selected, onSelect };

  useEffect(() => {
    let disposed = false;
    let destroy = () => {};
    void import("./TownScene").then(({ startTown }) => {
      if (disposed || !container.current) return;
      destroy = startTown(container.current, (id) => current.current.onSelect(id), (ready) => {
        scene.current = ready;
        ready.show(current.current.tiles, current.current.selected);
      });
    });
    return () => {
      disposed = true;
      scene.current = null;
      destroy();
    };
  }, []);

  useEffect(() => scene.current?.show(tiles, selected), [tiles, selected]);

  return <div ref={container} className="map" role="img" aria-label="街の地図" />;
}
