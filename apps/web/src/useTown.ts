import { useCallback, useEffect, useRef, useState } from "react";
import { type Api, ApiError, type Crop, type CropId, type Field, type GameTime, type Parcel, type Stock } from "./api";

export type Town = {
  parcels: Parcel[];
  stocks: Stock[];
  crops: Crop[];
  field: Field | undefined;
  gameTime: GameTime;
  receivedAt: number;
};

const POLL_MS = 2000;

/** 街の状態を定期的に取得し、操作を提供する。 */
export function useTown(api: Api, onUnauthorized: () => void) {
  const [town, setTown] = useState<Town | null>(null);
  const [message, setMessage] = useState("");
  const [offline, setOffline] = useState(false);
  const [busy, setBusy] = useState(false);
  const awaitingSeed = useRef<string | null>(null);
  const plantKey = useRef<{ request: string; key: string } | null>(null);
  const latest = useRef(0);

  const refresh = useCallback(async () => {
    const sequence = ++latest.current;
    try {
      const [parcels, stocks, crops, farm] = await Promise.all([api.parcels(), api.stocks(), api.crops(), api.fields()]);
      if (sequence !== latest.current) return; // 後から始めた取得を優先する
      const field = farm.fields[0];
      if (awaitingSeed.current && field?.planting?.id !== awaitingSeed.current) {
        setMessage("種が足りず、植えられませんでした");
        awaitingSeed.current = null;
      } else if (field?.planting?.status === "awaiting_seed") {
        awaitingSeed.current = field.planting.id;
      } else {
        awaitingSeed.current = null;
      }
      setTown({ parcels, stocks, crops, field, gameTime: farm.gameTime, receivedAt: Date.now() });
      setOffline(false);
    } catch (error) {
      if (sequence !== latest.current) return;
      if (error instanceof ApiError && error.status === 401) onUnauthorized();
      else setOffline(true);
    }
  }, [api, onUnauthorized]);

  useEffect(() => {
    void refresh();
    const timer = setInterval(() => void refresh(), POLL_MS);
    return () => {
      clearInterval(timer);
      latest.current++;
    };
  }, [refresh]);

  const run = async (action: () => Promise<unknown>, done: string) => {
    setBusy(true);
    try {
      await action();
      setMessage(done);
      await refresh();
    } catch (error) {
      if (error instanceof ApiError && error.status === 401) onUnauthorized();
      else setMessage(error instanceof Error ? error.message : "操作に失敗しました");
    } finally {
      setBusy(false);
    }
  };

  return {
    town,
    message,
    offline,
    busy,
    createField: (parcelId: string) => run(() => api.createField(parcelId), "畑を作りました"),
    plant: (fieldId: string, crop: CropId) =>
      run(async () => {
        // 応答を受け取れずに押し直した場合は、同じキーで再送する
        const request = `${fieldId}/${crop}`;
        if (plantKey.current?.request !== request) plantKey.current = { request, key: crypto.randomUUID() };
        try {
          const planting = await api.plant(fieldId, crop, plantKey.current.key);
          awaitingSeed.current = planting.status === "awaiting_seed" ? planting.id : null;
          plantKey.current = null;
        } catch (error) {
          if (error instanceof ApiError && error.status >= 400 && error.status < 500) plantKey.current = null;
          throw error;
        }
      }, "種をまきました"),
    harvest: (plantingId: string) => run(() => api.harvest(plantingId), "収穫しました。まもなく在庫に入ります"),
  };
}
