import { useCallback, useRef, useState } from "react";
import {
  type Account,
  type Api,
  ApiError,
  type Crop,
  type CropId,
  type Display,
  type Field,
  type GameTime,
  type Holdings,
  type Housing,
  type LandUse,
  type Parcel,
  type ParcelPurchase,
  type Population,
  type Production,
  type Retail,
  type Scenery,
  type Stock,
} from "./api";
import { usePoll } from "./usePoll";

export type Town = {
  parcels: Parcel[];
  holdings: Holdings;
  stocks: Stock[];
  crops: Crop[];
  fields: Field[];
  /** 口座の準備中はnull、取得できなければundefined。 */
  account: Account | null | undefined;
  /** 加工場とレシピ。取得できなければundefined。 */
  production: Production | undefined;
  /** 店舗と、並べられる加工品。取得できなければundefined。 */
  retail: Retail | undefined;
  /** 住宅と、その規則。取得できなければundefined。 */
  housing: Housing | undefined;
  /** 全員に見える街の様子。取得できなければundefined。 */
  scenery: Scenery | undefined;
  /** 人口と需要。取得できなければundefined。 */
  population: Population | undefined;
  /** 結果を待っている区画のID。 */
  purchasing: string[];
  gameTime: GameTime;
  receivedAt: number;
};

/** 一部のサービスが止まっていても、ほかの操作は続けられるようにする。 */
const orUndefined = (error: unknown) => {
  if (error instanceof ApiError && error.status === 401) throw error;
  return undefined;
};

/** 終わった区画の売買の結果を表す。 */
function purchaseResult({ status, cancelReason, selling }: ParcelPurchase & { selling: boolean }): string {
  if (status !== "cancelled") return selling ? "区画を運営に売りました" : "区画を購入しました";
  if (selling) return "区画を使っているため、売れませんでした。栽培、製造、住宅の建築を終え、棚の商品を取り下げてください";
  return cancelReason === "in_use" ? "区画が使用中のため、購入を取り消しました" : "代金を確保できず、区画の購入を取り消しました";
}

/** 街の状態を定期的に取得し、操作を提供する。 */
export function useTown(api: Api, onUnauthorized: () => void) {
  const [town, setTown] = useState<Town | null>(null);
  const [message, setMessage] = useState("");
  const [busy, setBusy] = useState(false);
  const awaitingSeed = useRef(new Set<string>());
  const purchases = useRef(new Map<string, ParcelPurchase & { selling: boolean }>());
  const offered = useRef(new Set<string>());
  const size = useRef<number | null>(null);
  const keys = useRef(new Map<string, string>());

  const load = useCallback(async () => {
    const [land, stocks, crops, farm, account, production, retail, housing, scenery, population, results] = await Promise.all([
      api.land(),
      api.stocks(),
      api.crops(),
      api.fields(),
      api.account().catch(orUndefined),
      api.production().catch(orUndefined),
      api.retail().catch(orUndefined),
      api.housing().catch(orUndefined),
      api.scenery().catch(orUndefined),
      api.population().catch(orUndefined),
      Promise.all([...purchases.current.values()].map((p) => api.purchase(p.id).then((next) => ({ ...next, selling: p.selling }), () => p))),
    ]);
    return { ...land, stocks, crops, ...farm, account, production, retail, housing, scenery, population, results };
  }, [api]);

  const apply = useCallback(({ results, ...data }: Awaited<ReturnType<typeof load>>) => {
    // 操作の結果のほうが大切なので、先に設定して上書きさせる
    if (size.current !== null && data.parcels.length > size.current) setMessage("街が広がり、新しい区画ができました");
    size.current = data.parcels.length;
    for (const purchase of results) {
      if (purchase.status === "preparing" || purchase.status === "pending") continue;
      // 支払い待ちの時点で、所有者はすでに変わっている
      if (purchases.current.delete(purchase.id)) {
        setMessage(purchaseResult(purchase));
        if (purchase.selling && purchase.status !== "cancelled") offered.current.delete(purchase.parcelId);
      }
    }
    const mine = new Map(data.parcels.filter((p) => p.ownership === "mine").map((p) => [p.id, p]));
    const buybacks = new Set([...purchases.current.values()].filter((p) => p.selling).map((p) => p.parcelId));
    for (const id of offered.current) {
      if (!mine.has(id) && !buybacks.has(id)) setMessage("売り出していた区画が売れました");
    }
    offered.current = new Set([...mine.values()].filter((p) => p.resale?.askingPrice != null).map((p) => p.id));
    const plantings = new Map(data.fields.flatMap((f) => (f.planting ? [[f.planting.id, f.planting.status]] : [])));
    for (const id of awaitingSeed.current) {
      if (!plantings.has(id)) setMessage("種が足りず、植えられませんでした");
    }
    awaitingSeed.current = new Set([...plantings].filter(([, status]) => status === "awaiting_seed").map(([id]) => id!));
    setTown({ ...data, purchasing: [...purchases.current.values()].map((p) => p.parcelId), receivedAt: Date.now() });
  }, []);

  const { offline, refresh } = usePoll(load, apply, onUnauthorized);

  /** 操作を行い、結果を表示する。成功したかどうかを返す。 */
  const run = async (action: () => Promise<unknown>, done: string): Promise<boolean> => {
    setBusy(true);
    try {
      await action();
      setMessage(done);
      await refresh();
      return true;
    } catch (error) {
      if (error instanceof ApiError && error.status === 401) onUnauthorized();
      else setMessage(error instanceof Error ? error.message : "操作に失敗しました");
      return false;
    } finally {
      setBusy(false);
    }
  };

  /** 応答を受け取れずに同じ操作をやり直した場合は、同じキーで再送する。 */
  const withKey = async <T,>(request: string, send: (key: string) => Promise<T>): Promise<T> => {
    const key = keys.current.get(request) ?? crypto.randomUUID();
    keys.current.set(request, key);
    try {
      const result = await send(key);
      keys.current.delete(request);
      return result;
    } catch (error) {
      if (error instanceof ApiError && error.status >= 400 && error.status < 500) keys.current.delete(request);
      throw error;
    }
  };

  return {
    town,
    message,
    offline,
    busy,
    run,
    withKey,
    clearMessage: () => setMessage(""),
    createField: (parcelId: string) => run(() => api.createField(parcelId), "畑を作りました"),
    plant: (fieldId: string, crop: CropId) =>
      run(async () => {
        const planting = await withKey(`plant/${fieldId}/${crop}`, (key) => api.plant(fieldId, crop, key));
        if (planting.status === "awaiting_seed") awaitingSeed.current.add(planting.id);
      }, "種をまきました"),
    harvest: (plantingId: string) => run(() => api.harvest(plantingId), "収穫しました。まもなく在庫に入ります"),
    installWorkshop: (parcelId: string) =>
      run(() => withKey(`workshop/${parcelId}`, (key) => api.installWorkshop(parcelId, key)), "加工場の設置を受け付けました"),
    startRun: (workshopId: string, recipe: string, batches: number) =>
      run(() => withKey(`run/${workshopId}/${recipe}/${batches}`, (key) => api.startRun(workshopId, recipe, batches, key)), "製造を受け付けました"),
    installShop: (parcelId: string) =>
      run(() => withKey(`shop/${parcelId}`, (key) => api.installShop(parcelId, key)), "店舗の設置を受け付けました"),
    buildHouse: (parcelId: string) =>
      run(() => withKey(`house/${parcelId}`, (key) => api.buildHouse(parcelId, key)), "住宅の建築を受け付けました"),
    placeDisplay: (shopId: string, display: Pick<Display, "shelf" | "item" | "unitPrice" | "quantity">) =>
      run(() => withKey(`display/${shopId}/${JSON.stringify(display)}`, (key) => api.placeDisplay(shopId, display, key)), "棚に並べています"),
    withdrawDisplay: (displayId: string) => run(() => api.withdrawDisplay(displayId), "取り下げを受け付けました"),
    purchaseParcel: (parcelId: string, request: { use: LandUse } | { price: number }) =>
      run(async () => {
        const purchase = await withKey(`parcel/${parcelId}/${JSON.stringify(request)}`, (key) => api.purchaseParcel(parcelId, request, key));
        purchases.current.set(purchase.id, { ...purchase, selling: false });
      }, "区画の購入を受け付けました"),
    offerParcel: (parcelId: string, price: number) => run(() => api.offerParcel(parcelId, price), "区画を売り出しました"),
    withdrawParcel: (parcelId: string) => run(() => api.withdrawParcel(parcelId), "売り出しをやめました"),
    sellToOperator: (parcelId: string) =>
      run(async () => {
        const purchase = await withKey(`buyback/${parcelId}`, (key) => api.sellToOperator(parcelId, key));
        purchases.current.set(purchase.id, { ...purchase, selling: true });
      }, "区画の売却を受け付けました"),
  };
}
