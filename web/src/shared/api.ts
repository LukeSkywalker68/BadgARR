export class ApiError extends Error {
  status: number;
  constructor(message: string, status: number) {
    super(message);
    this.status = status;
  }
}

export type Api = {
  get: <T = any>(path: string) => Promise<T>;
  post: <T = any>(path: string, body?: unknown) => Promise<T>;
  put: <T = any>(path: string, body?: unknown) => Promise<T>;
  del: <T = any>(path: string) => Promise<T>;
};

/** makeApi calls JSON endpoints and turns {"error"} answers into ApiError. */
export function makeApi(headers: Record<string, string> = {}): Api {
  async function call<T>(path: string, init: RequestInit = {}): Promise<T> {
    const res = await fetch(path, {
      credentials: "same-origin",
      ...init,
      headers: { "Content-Type": "application/json", ...headers, ...(init.headers || {}) },
    });
    let data: any = null;
    try {
      data = await res.json();
    } catch {
      /* not JSON */
    }
    if (!res.ok) throw new ApiError((data && data.error) || `Request failed (${res.status})`, res.status);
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
