import { type FormEvent, useCallback, useEffect, useMemo, useState } from "react";
import { createApi, devLogin, type Player } from "./api";
import { TownView } from "./TownView";

const TOKEN_KEY = "townseed.token";

type Session = { status: "loading" | "failed" } | { status: "unregistered" } | { status: "ready"; player: Player };

export function App() {
  const [token, setToken] = useState(() => sessionStorage.getItem(TOKEN_KEY));
  const [expired, setExpired] = useState(false);

  const logout = useCallback(() => {
    sessionStorage.removeItem(TOKEN_KEY);
    setToken(null);
    setExpired(false);
  }, []);

  /** トークンが使えなくなったとき、理由を示してログイン画面に戻す。 */
  const expire = useCallback(() => {
    logout();
    setExpired(true);
  }, [logout]);

  // 遅れて届いた前の人の応答を次の人の画面に出さないよう、トークンごとに状態を作り直す
  if (token) return <SignedIn key={token} token={token} onLogout={logout} onUnauthorized={expire} />;
  // 開発用IdPは誰でもログインできるため、本番用のビルドには含めない
  if (!import.meta.env.DEV) return <Welcome><p>ログイン機能は準備中です</p></Welcome>;
  return (
    <Welcome>
      {expired && <p role="status">ログインの有効期限が切れました。もう一度ログインしてください</p>}
      <NameForm
        label="開発用のログイン名"
        hint="半角の英小文字、数字、ハイフン"
        pattern="[a-z0-9\-]{1,32}"
        submit="ログイン"
        onSubmit={async (name) => {
          const issued = await devLogin(name);
          sessionStorage.setItem(TOKEN_KEY, issued);
          setToken(issued);
        }}
      />
    </Welcome>
  );
}

type SignedInProps = { token: string; onLogout: () => void; onUnauthorized: () => void };

function SignedIn({ token, onLogout, onUnauthorized }: SignedInProps) {
  const [session, setSession] = useState<Session>({ status: "loading" });
  const api = useMemo(() => createApi(token), [token]);

  const load = useCallback(() => {
    let cancelled = false;
    setSession({ status: "loading" });
    api.me().then(
      (player) => {
        if (!cancelled) setSession(player ? { status: "ready", player } : { status: "unregistered" });
      },
      (error) => {
        if (cancelled) return;
        if (error.status === 401) onUnauthorized();
        else setSession({ status: "failed" });
      },
    );
    return () => {
      cancelled = true;
    };
  }, [api, onUnauthorized]);

  useEffect(() => load(), [load]);

  // 名前を間違えてログインしても、やり直せるようにする
  const relogin = <button type="button" className="relogin" onClick={onLogout}>別の名前でログインする</button>;
  switch (session.status) {
    case "loading":
      return <Welcome><p role="status">読み込んでいます</p></Welcome>;
    case "failed":
      return <Welcome><p role="alert">サーバーに接続できません</p><button type="button" onClick={load}>再試行</button>{relogin}</Welcome>;
    case "unregistered":
      return (
        <Welcome>
          <p>このログイン名は、まだ街に登録されていません。街での名前を決めると参加できます。</p>
          <NameForm
            label="街での名前"
            hint="1〜20文字"
            submit="街に参加する"
            onSubmit={async (name) => setSession({ status: "ready", player: await api.register(name) })}
          />
          {relogin}
        </Welcome>
      );
    case "ready":
      return <TownView api={api} player={session.player} onLogout={onLogout} onUnauthorized={onUnauthorized} />;
  }
}

function Welcome({ children }: { children: React.ReactNode }) {
  return (
    <main className="welcome">
      <h1>Townseed</h1>
      <p>小さな種から、ひとつの街へ。</p>
      {children}
    </main>
  );
}

type NameFormProps = { label: string; hint: string; submit: string; pattern?: string; onSubmit: (name: string) => Promise<void> };

function NameForm({ label, hint, submit, pattern, onSubmit }: NameFormProps) {
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  const handle = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    const name = String(new FormData(event.currentTarget).get("name")).trim();
    setBusy(true);
    try {
      await onSubmit(name);
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : "処理に失敗しました");
    } finally {
      setBusy(false);
    }
  };

  return (
    <form onSubmit={handle} key={label}>
      <label>
        {label}
        <input name="name" required maxLength={32} pattern={pattern} title={hint} autoComplete="off" />
      </label>
      <small>{hint}</small>
      <button type="submit" disabled={busy}>{submit}</button>
      {error && <p role="alert">{error}</p>}
    </form>
  );
}
