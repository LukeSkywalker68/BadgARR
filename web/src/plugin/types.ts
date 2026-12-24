import type { AgeMark } from "../shared/player";
import type { SiloStyle } from "../shared/siloStyle";
import type { RatingIcons } from "../site/types";

export type Waiting = { userCode: string; expiresAt: string; state: string; message: string };
export type SiloConnect = Waiting & { code: string; activatePath: string };
export type Pair = Waiting & { badgarrUrl: string; verifyUrl: string };

export type Status = {
  version: string;
  silo: {
    method: "session" | "apikey" | "";
    ok: boolean;
    account?: string;
    server: string;
    message?: string;
    images?: number;
    imageLimit?: number;
    connect: SiloConnect | null;
  };
  badgarr: {
    linked: boolean;
    source: "paired" | "settings" | "";
    server?: string;
    profile?: string;
    locked: boolean;
    /** To open BadgARR; empty when only its host's public IP address is known. */
    badgarrUrl?: string;
    /** Its address as shown, never an IP address: empty when it has no name. */
    badgarrName?: string;
    lastCheck?: string;
    lastApplied?: string;
    nextCheck?: string;
    ok: boolean;
    message?: string;
    running: boolean;
    job?: string;
    every: number;
    /** A problem with the link that does not stop the sync, such as plain http. */
    warning?: string;
    pair: Pair | null;
  };
};

export type CurrentBadge = { id: string; label: string; enabled: boolean; position: string; values: { key: string; image: string }[] };
export type CurrentRating = { id: string; label: string; enabled: boolean; position: string; image?: string };
export type Current = {
  preset: string; level: number; size: number; imageScale: number; style: SiloStyle;
  badges: CurrentBadge[]; ratings: CurrentRating[]; images: number; imageLimit: number;
};
export type Job = { state: string; total: number; uploaded: number; log: string[]; summary?: string; error?: string };

/** A title of this Silo, for the preview (api/poster). */
export type Title = {
  id: number;
  title: string; year?: number; kind: string; series?: string; image: string;
  badges?: Record<string, string>; ratings?: Record<string, number>;
  /** Its page in the web player: the age rating, minutes, a series' counts and its scores (of 100) by source. */
  rating?: string; runtime?: number; seasons?: number; episodes?: number;
  scores?: Record<string, { score: number; votes?: number }>;
  player?: { saved: boolean; icons: RatingIcons; age?: AgeMark };
  iconsDir: string;
  /** For its page: the artwork (relative to this page), and what Silo says of it. */
  backdrop?: string; logo?: string; overview?: string; genres?: string[]; studio?: string;
};
