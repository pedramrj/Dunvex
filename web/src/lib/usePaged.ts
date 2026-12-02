import { useCallback, useEffect, useRef, useState } from "react";
import { api } from "./api";

/**
 * A list the server hands out a page at a time, newest first (?limit=,
 * ?before= the last id seen). A refresh re-reads the newest page and keeps the
 * older pages already loaded; a refresh that fails keeps what is on screen and
 * says it is stale, and never turns into an empty list. Only one refresh runs
 * at a time, and an answer for filters no longer shown is dropped.
 */
export function usePaged<T extends { id: number }>(url: string | null, page: number, refreshMs = 0) {
  const [list, setList] = useState<T[] | null>(null);
  const [more, setMore] = useState(false);
  const [err, setErr] = useState("");
  const [stale, setStale] = useState("");
  const [loadingMore, setLoadingMore] = useState(false);
  const current = useRef(url);
  const busy = useRef(false);
  const seq = useRef(0);
  const sep = url?.includes("?") ? "&" : "?";

  const first = useCallback((quiet: boolean) => {
    if (!url || (quiet && busy.current)) return;
    const my = ++seq.current;
    busy.current = true;
    api<T[]>(`${url}${sep}limit=${page}`)
      .then((fresh) => {
        if (my !== seq.current) return;
        const full = fresh.length === page;
        // the newest page covers every order down to its last id: older rows
        // already loaded stay, newer ones are what the server says now
        setList((cur) => (quiet && cur && full ? [...fresh, ...cur.filter((o) => o.id < fresh[fresh.length - 1].id)] : fresh));
        if (!quiet || !full) setMore(full);
        setErr("");
        setStale("");
      })
      .catch((e: Error) => {
        if (my !== seq.current) return;
        if (quiet) setStale(e.message);
        else setErr(e.message);
      })
      .finally(() => {
        if (my === seq.current) busy.current = false;
      });
  }, [url, page, sep]);

  useEffect(() => {
    current.current = url;
    setList(null);
    setErr("");
    setStale("");
    setMore(false);
    first(false);
    if (!refreshMs) return;
    const id = setInterval(() => first(true), refreshMs);
    return () => clearInterval(id);
  }, [first, refreshMs, url]);

  const loadMore = useCallback(() => {
    if (!url || !list?.length || loadingMore) return;
    const asked = url;
    setLoadingMore(true);
    api<T[]>(`${url}${sep}limit=${page}&before=${list[list.length - 1].id}`)
      .then((older) => {
        if (current.current !== asked) return;
        setList((cur) => {
          const have = new Set((cur ?? []).map((o) => o.id));
          return [...(cur ?? []), ...older.filter((o) => !have.has(o.id))];
        });
        setMore(older.length === page);
        setStale("");
      })
      .catch((e: Error) => { if (current.current === asked) setStale(e.message); })
      .finally(() => setLoadingMore(false));
  }, [url, sep, page, list, loadingMore]);

  return { list, more, err, stale, loadingMore, loadMore, reload: () => first(false), refresh: () => first(true) };
}
