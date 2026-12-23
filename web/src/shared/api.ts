export class ApiError extends Error {
  status: number;
  /** The form's field the error is about, when it is about one. */
  field?: string;
  constructor(message: string, status: number, field?: string) {
    super(message);
    this.status = status;
    this.field = field;
  }
}

export type Api = {
  get: <T = any>(path: string) => Promise<T>;
  post: <T = any>(path: string, body?: unknown) => Promise<T>;
  put: <T = any>(path: string, body?: unknown) => Promise<T>;
  del: <T = any>(path: string) => Promise<T>;
};

/** A request that failed in this browser, for the Logs page. */
export type FailedRequest = { time: string; method: string; path: string; status: number; note: string };

const FAILED_KEY = "badgarr:failed-requests";
const MAX_FAILED = 50;

/** failedRequests are this tab's recent failed requests, newest last. */
export function failedRequests(): FailedRequest[] {
  try {
    const list = JSON.parse(sessionStorage.getItem(FAILED_KEY) || "[]");
    return Array.isArray(list) ? list : [];
  } catch {
    return [];
  }
}

export function clearFailedRequests() {
  try {
    sessionStorage.removeItem(FAILED_KEY);
  } catch {
    /* storage off */
  }
}

function noteFailure(f: FailedRequest) {
  try {
    sessionStorage.setItem(FAILED_KEY, JSON.stringify([...failedRequests(), f].slice(-MAX_FAILED)));
  } catch {
    /* storage off or full */
  }
}

/** refuser names what answered a request with a page instead of BadgARR's
 * JSON: a web firewall or proxy in front of BadgARR. "" when unknown. */
export function refuser(text: string): string {
  if (/crowdsec/i.test(text)) return "CrowdSec, a web firewall in front of BadgARR";
  if (/cloudflare/i.test(text)) return "Cloudflare, in front of BadgARR";
  if (/<html|<!doctype/i.test(text)) return "a proxy in front of BadgARR";
  return "";
}

/** makeApi calls JSON endpoints and turns {"error"} answers into ApiError.
 * A failure is also noted for the Logs page, naming a firewall or proxy
 * that answered instead of BadgARR. */
export function makeApi(headers: Record<string, string> = {}): Api {
  async function call<T>(path: string, init: RequestInit = {}): Promise<T> {
    const method = (init.method || "GET").toUpperCase();
    const where = path.split("?")[0];
    let res: Response;
    try {
      res = await fetch(path, {
        credentials: "same-origin",
        ...init,
        headers: { "Content-Type": "application/json", ...headers, ...(init.headers || {}) },
      });
    } catch (e) {
      noteFailure({ time: new Date().toISOString(), method, path: where, status: 0, note: "No answer: offline, or the connection was cut." });
      throw e;
    }
    const text = await res.text().catch(() => "");
    let data: any = null;
    try {
      data = text ? JSON.parse(text) : null;
    } catch {
      /* not JSON */
    }
    if (!res.ok) {
      const by = data && data.error ? "" : refuser(text);
      const msg = (data && data.error) || (by ? `Refused by ${by} (${res.status}), not by BadgARR` : `Request failed (${res.status})`);
      noteFailure({ time: new Date().toISOString(), method, path: where, status: res.status, note: msg });
      throw new ApiError(msg, res.status, typeof data?.field === "string" ? data.field : undefined);
    }
    return data as T;
  }
  return {
    get: (path) => call(path),
    post: (path, body) => call(path, { method: "POST", body: JSON.stringify(body ?? {}) }),
    put: (path, body) => call(path, { method: "PUT", body: JSON.stringify(body ?? {}) }),
    del: (path) => call(path, { method: "DELETE" }),
  };
}

export const errText = (e: unknown) => (e instanceof Error ? e.message : String(e));
