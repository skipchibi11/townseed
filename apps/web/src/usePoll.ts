import { useCallback, useEffect, useRef, useState } from "react";
import { ApiError } from "./api";

const POLL_MS = 2000;

/** loadを定期的に呼び、結果をonDataへ渡す。loadとonDataは、作り直すと取得をやり直す。 */
export function usePoll<T>(load: () => Promise<T>, onData: (data: T) => void, onUnauthorized: () => void) {
  const [offline, setOffline] = useState(false);
  const latest = useRef(0);

  const refresh = useCallback(async () => {
    const sequence = ++latest.current;
    try {
      const data = await load();
      if (sequence !== latest.current) return; // 後から始めた取得を優先する
      onData(data);
      setOffline(false);
    } catch (error) {
      if (sequence !== latest.current) return;
      if (error instanceof ApiError && error.status === 401) onUnauthorized();
      else setOffline(true);
    }
  }, [load, onData, onUnauthorized]);

  useEffect(() => {
    void refresh();
    const timer = setInterval(() => void refresh(), POLL_MS);
    return () => {
      clearInterval(timer);
      latest.current++;
    };
  }, [refresh]);

  return { offline, refresh };
}
