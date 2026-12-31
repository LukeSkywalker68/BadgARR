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

/** appHash answers h when it is a page of this app ("#/pack/…"), else "". */
function appHash(h: string | null): string {
  return h && h.length <= 2000 && /^#\/[^\s]*$/.test(h) ? h : "";
}

export function rememberNext(hash: string) {
  const h = appHash(hash);
  if (h) sessionStorage.setItem(NEXT, h);
}

export function AppProvider({ me: initial, children }: { me: Me; children: ReactNode }) {
  const [me, setMe] = useState(initial);
  const [favorites, setFavorites] = useState<Set<string>>(new Set());
  const [toastText, setToastText] = useState("");
  const timer = useRef<number>(0);
  const catalogRef = useRef<Promise<Catalog> | null>(null);
  const [cachedCatalog, setCachedCatalog] = useState<Catalog | null>(null);
  const kitRef = useRef<Promise<Kit> | null>(null);
  // Favorite changes can overlap, and their answers come back in any order:
  // each answer only sets its own pack, and only the latest change of that
  // pack counts. favSeq numbers each pack's changes made on this page.
  const favSeq = useRef(new Map<string, number>());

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
    favSeq.current.clear();
    api
      .get<{ favorites: string[] }>("/api/favorites")
      .then((r) =>
        setFavorites((cur) => {
          // Packs changed here meanwhile keep what their own answers said.
          const next = new Set(r.favorites);
          for (const u of favSeq.current.keys()) (cur.has(u) ? next.add(u) : next.delete(u));
          return next;
        }),
      )
      .catch(() => {});
    const next = sessionStorage.getItem(NEXT);
    sessionStorage.removeItem(NEXT);
    // In the sign-in page's place, so Back does not lead there again.
    if (next !== null || location.hash.startsWith("#/signin")) location.replace(appHash(next) || "#/");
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
      const seq = (favSeq.current.get(url) || 0) + 1;
      favSeq.current.set(url, seq);
      try {
        const r = await api.post<{ favorites: string[] }>("/api/favorites", { pack: url, on });
        const now = r.favorites.includes(url);
        if (favSeq.current.get(url) === seq)
          setFavorites((cur) => {
            const next = new Set(cur);
            if (now) next.add(url);
            else next.delete(url);
            return next;
          });
        return now;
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

// The address of the page with unsaved changes; "" when there is none.
let unsaved = "";
export const dropUnsaved = () => {
  unsaved = "";
};

/** useUnsaved asks before the changes of the page at own are lost: when the
 * tab closes, and when another page opens (mayLeave). */
export function useUnsaved(dirty: boolean, own: string) {
  useEffect(() => {
    if (!dirty) return;
    const stop = (e: BeforeUnloadEvent) => e.preventDefault();
    unsaved = own;
    window.addEventListener("beforeunload", stop);
    return () => {
      dropUnsaved();
      window.removeEventListener("beforeunload", stop);
    };
  }, [dirty, own]);
}

/** mayLeave says whether the page may give way to the one at hash. */
export function mayLeave(hash: string): boolean {
  if (unsaved && hash !== unsaved && !hash.startsWith(unsaved + "/")) {
    if (!confirm("Your changes are not saved. Leave this page and lose them?")) return false;
    dropUnsaved();
  }
  return true;
}

/** useHash follows location.hash. Opening the sign-in page from any page
 * remembers that page, so signing in returns there. */
export function useHash() {
  const [hash, setHash] = useState(location.hash || "#/");
  useEffect(() => {
    let last = location.hash || "#/";
    setHash(last); // the first page may have moved on already, as sign-in does
    const on = () => {
      const now = location.hash || "#/";
      if (!mayLeave(now)) {
        history.pushState(null, "", last); // the page stays, and so does its address
        return;
      }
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

/** useLoad runs an async loader and tracks its result. While a new load
 * runs, and when it fails, the last result stays (a reload does not blank the page, and Studio
 * keeps its preview while another style loads); a page that must never show
 * another resource's data keys its component by that resource instead (packs,
 * pairing codes, profiles). */
export function useLoad<T>(fn: () => Promise<T>, deps: unknown[]) {
  const [state, setState] = useState<{ data?: T; error?: Error & { status?: number }; loading: boolean }>({ loading: true });
  const [tick, setTick] = useState(0);
  useEffect(() => {
    let live = true;
    setState((s) => ({ ...s, loading: true }));
    fn().then(
      (data) => live && setState({ data, loading: false }),
      (error) => live && setState((s) => ({ ...s, error, loading: false })),
    );
    return () => {
      live = false;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [...deps, tick]);
  return { ...state, reload: () => setTick((t) => t + 1) };
}
