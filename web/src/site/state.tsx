import { createContext, useCallback, useContext, useEffect, useRef, useState, type ReactNode } from "react";
import { makeApi, type Api } from "../shared/api";
import type { Catalog, Kit, Me } from "./types";

export const api: Api = makeApi({ "X-Badgarr": "1" });

type AppState = {
  me: Me;
  reloadMe: () => Promise<void>;
  favorites: Set<string>;
  toggleFavorite: (url: string) => Promise<boolean>;
  catalog: () => Promise<Catalog>;
  cachedCatalog: Catalog | null;
  kit: () => Promise<Kit>;
  toast: (text: string) => void;
};

const Ctx = createContext<AppState | null>(null);
export const useApp = () => useContext(Ctx)!;

export function go(hash: string) {
  location.hash = hash;
}

/** NEXT keeps where to return after signing in, across OAuth redirects. */
const NEXT = "badgarr.next";
export function rememberNext(hash: string) {
  sessionStorage.setItem(NEXT, hash);
}

export function AppProvider({ me: initial, children }: { me: Me; children: ReactNode }) {
  const [me, setMe] = useState(initial);
  const [favorites, setFavorites] = useState<Set<string>>(new Set());
  const [toastText, setToastText] = useState("");
  const timer = useRef<number>(0);
  const catalogRef = useRef<Promise<Catalog> | null>(null);
  const [cachedCatalog, setCachedCatalog] = useState<Catalog | null>(null);
  const kitRef = useRef<Promise<Kit> | null>(null);

  const toast = useCallback((text: string) => {
    setToastText(text);
    window.clearTimeout(timer.current);
    timer.current = window.setTimeout(() => setToastText(""), 2600);
  }, []);

  const reloadMe = useCallback(async () => {
    setMe(await api.get<Me>("/api/me"));
  }, []);

  useEffect(() => {
    if (!me.user) {
      setFavorites(new Set());
      return;
    }
    api.get<{ favorites: string[] }>("/api/favorites").then((r) => setFavorites(new Set(r.favorites))).catch(() => {});
    const next = sessionStorage.getItem(NEXT);
    if (next) {
      sessionStorage.removeItem(NEXT);
      go(next);
    }
  }, [me.user]);

  const toggleFavorite = useCallback(
    async (url: string) => {
      if (!me.user) {
        rememberNext(location.hash);
        go("#/signin");
        toast("Sign in to keep favorites.");
        return false;
      }
      const on = !favorites.has(url);
      try {
        const r = await api.post<{ favorites: string[] }>("/api/favorites", { pack: url, on });
        setFavorites(new Set(r.favorites));
        return r.favorites.includes(url);
      } catch (e) {
        toast(e instanceof Error ? e.message : String(e));
        return !on;
      }
    },
    [me.user, favorites, toast],
  );

  const catalog = useCallback(() => {
    if (!catalogRef.current) {
      catalogRef.current = api.get<Catalog>("/api/packs").then((c) => {
        setCachedCatalog(c);
        return c;
      });
      catalogRef.current.catch(() => (catalogRef.current = null));
    }
    return catalogRef.current;
  }, []);

  const kit = useCallback(() => {
    if (!kitRef.current) {
      kitRef.current = api.get<Kit>("/api/targets");
      kitRef.current.catch(() => (kitRef.current = null));
    }
    return kitRef.current;
  }, []);

  return (
    <Ctx.Provider value={{ me, reloadMe, favorites, toggleFavorite, catalog, cachedCatalog, kit, toast }}>
      {children}
      {toastText && <div className="toast" role="status">{toastText}</div>}
    </Ctx.Provider>
  );
}

/** useHash follows location.hash. Opening the sign-in page from any page
 * remembers that page, so signing in returns there. */
export function useHash() {
  const [hash, setHash] = useState(location.hash || "#/");
  useEffect(() => {
    let last = location.hash || "#/";
    const on = () => {
      const now = location.hash || "#/";
      if (now.startsWith("#/signin") && !last.startsWith("#/signin") && !sessionStorage.getItem(NEXT)) rememberNext(last);
      last = now;
      setHash(now);
      window.scrollTo(0, 0);
    };
    window.addEventListener("hashchange", on);
    return () => window.removeEventListener("hashchange", on);
  }, []);
  return hash;
}

/** useLoad runs an async loader and tracks its result. */
export function useLoad<T>(fn: () => Promise<T>, deps: unknown[]) {
  const [state, setState] = useState<{ data?: T; error?: Error & { status?: number }; loading: boolean }>({ loading: true });
  const [tick, setTick] = useState(0);
  useEffect(() => {
    let live = true;
    setState((s) => ({ ...s, loading: true }));
    fn().then(
      (data) => live && setState({ data, loading: false }),
      (error) => live && setState({ error, loading: false }),
    );
    return () => {
      live = false;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [...deps, tick]);
  return { ...state, reload: () => setTick((t) => t + 1) };
}
