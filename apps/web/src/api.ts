// 各サービスのAPI。型は contracts/openapi に合わせる。

export type CropId = "carrot" | "potato" | "tomato" | "wheat" | "strawberry";

export type Crop = { id: CropId; growthDays: number; produce: number; seeds: number };

export type Parcel = {
  id: string;
  x: number;
  y: number;
  terrain: "plain" | "water";
  ownership: "none" | "mine" | "other";
};

export type Planting = {
  id: string;
  crop: CropId;
  status: "awaiting_seed" | "growing" | "harvested" | "rejected";
  startedAt: number | null;
  maturesAt: number | null;
};

export type Field = { id: string; parcelId: string; planting: Planting | null };

export type GameTime = { seconds: number; rate: number };

export type Player = { id: string; displayName: string };

export type Stock = { item: string; onHand: number };

export class ApiError extends Error {
  readonly status: number;
  readonly code: string;

  constructor(status: number, code: string, message: string) {
    super(message);
    this.status = status;
    this.code = code;
  }
}

export type Api = ReturnType<typeof createApi>;

export function createApi(token: string) {
  async function call<T>(method: string, path: string, body?: unknown, headers: Record<string, string> = {}): Promise<T> {
    let response: Response;
    try {
      response = await fetch(`/api${path}`, {
        method,
        headers: { Authorization: `Bearer ${token}`, "Content-Type": "application/json", ...headers },
        body: body === undefined ? undefined : JSON.stringify(body),
      });
    } catch {
      throw new ApiError(0, "network", "サーバーに接続できません");
    }
    const payload = await response.json().catch(() => null);
    if (!response.ok) {
      const error = payload?.error;
      throw new ApiError(response.status, error?.code ?? "unknown", error?.message ?? "サーバーに接続できません");
    }
    return payload as T;
  }

  return {
    async me(): Promise<Player | null> {
      try {
        return await call<Player>("GET", "/player/v1/players/me");
      } catch (error) {
        if (error instanceof ApiError && error.code === "not_registered") return null;
        throw error;
      }
    },
    register: (displayName: string) => call<Player>("POST", "/player/v1/players", { displayName }),
    parcels: async () => (await call<{ parcels: Parcel[] }>("GET", "/land/v1/parcels")).parcels,
    stocks: async () => (await call<{ stocks: Stock[] }>("GET", "/inventory/v1/stocks")).stocks,
    crops: async () => (await call<{ crops: Crop[] }>("GET", "/farm/v1/crops")).crops,
    fields: () => call<{ gameTime: GameTime; fields: Field[] }>("GET", "/farm/v1/fields"),
    createField: (parcelId: string) => call<Field>("POST", "/farm/v1/fields", { parcelId }),
    /** 再送するときは、二重に植えないよう同じkeyを渡す。 */
    plant: (fieldId: string, crop: CropId, key: string) =>
      call<Planting>("POST", `/farm/v1/fields/${fieldId}/plantings`, { crop }, { "Idempotency-Key": key }),
    harvest: (plantingId: string) => call<Planting>("POST", `/farm/v1/plantings/${plantingId}/harvest`),
  };
}

/** 開発用IdPからトークンを得る。本番では外部IdPのログインに置き換える。 */
export async function devLogin(name: string): Promise<string> {
  const response = await fetch("/api/devidp/token", { method: "POST", body: JSON.stringify({ name }) });
  if (!response.ok) throw new ApiError(response.status, "login_failed", "ログインできませんでした");
  return ((await response.json()) as { token: string }).token;
}
