import type { SiloStyle } from "../shared/siloStyle";

export type User = { id: number; email: string; username?: string; name: string; avatar?: string; isAdmin: boolean; created?: string };
export type Me = {
  user: User | null;
  version: string;
  signIn: { github: boolean; google: boolean; email: boolean; oidc?: string };
  emailByLog: boolean;
  signups: string;
  /** New accounts need an invitation (sign-ups are closed). */
  inviteOnly?: boolean;
  /** The shortest password an account may have. */
  passwordMin?: number;
  posterLookup?: boolean;
};

export type CatalogPack = {
  url: string; name: string; creator: string; creatorUrl?: string; note?: string; collection: string;
  badges: number; groups?: number; groupNames?: string[]; kind?: string; bg?: string; animated?: boolean;
  popularity?: number; preview?: { i: string; n: string }[];
};
export type Catalog = { packs: CatalogPack[]; collections?: { id: string; name: string }[] };

export type Filter = {
  id: string; name: string; groupId?: string; imageURL?: string; pattern?: string; isEnabled?: boolean;
  tagStyle?: string; tagColor?: string; textColor?: string; borderColor?: string;
};
// groups is null in packs from older servers that had none.
export type Pack = { filters: Filter[]; groups?: { id: string; name: string }[] | null; broken?: string[] };

export type Target = { badge: string; key: string; label: string; parts?: string[] };
/** A rating logo; an SVG one is drawn as PNG in the browser before it is saved (Silo takes no SVG). */
export type RatingLogo = { key: string; name: string; url: string; set: string; svg?: boolean };
export type RatingBadge = { id: string; label: string; defaultPosition: string; logos: RatingLogo[] };
export type Kit = {
  targets: Target[]; badges: Record<string, string>; order: string[];
  ratings: RatingBadge[]; positions: { id: string; label: string }[]; defaultPositions: Record<string, string>;
  sizes: { level: number; label: string }[]; minLevel: number; maxLevel: number;
  cornerLimit: number; railLimit: number;
  /** Badges that also take values from the library (studios, networks, other languages and age ratings). */
  open?: Record<string, boolean>;
  /** The listed languages, with the flag each is drawn with. */
  languages?: { code: string; name: string; flag: string }[];
  maxValueImages?: number;
  /** Badges with no value images, which a profile only turns on or off. */
  switches?: string[];
};

/** A value of an open badge on the user's Silo titles: how many have it, and a title's TMDB ID (studio and network logos). */
export type LibraryValue = { key: string; count: number; tmdb?: string };

export type Plate = { fill?: string; border?: string; style?: string };
export type Look = { standard: boolean; plate?: string; border?: string; shape?: string };
export type Assignment = { target: string; name: string; imageURL: string; imageData?: string; plate?: Plate; design?: unknown };
/** imageData is the PNG (a data: address) the browser drew of an SVG logo. */
export type RatingSetting = { id: string; enabled: boolean; position?: string; logo: string; imageData?: string };
export type ProfileData = {
  assignments: Assignment[]; enableBadges: boolean; replaceExisting: boolean; fillCombined: boolean;
  badgeSize: number; manageRatings: boolean; ratings: RatingSetting[] | null;
  positions?: Record<string, string>;
  look?: Look | null;
  /** Open badges shown only for values with an image (the others get an invisible one). */
  imageOnly?: string[];
  /** order: badges that share a place, top to bottom (badge and rating badge ids); empty is Silo's order. */
  order?: string[];
  /** Badges turned on (true) or off (false) in Silo; others follow the images. */
  badgeOn?: Record<string, boolean>;
};
export type Profile = { id: number; name: string; packUrl: string; packName: string; data: ProfileData; updated: string };

/** profileBody is a profile to save, its data as one JSON string: a web
 * firewall in front of BadgARR (CrowdSec's AppSec) refuses a JSON body with
 * more than about a thousand fields, which a profile with many made badges has. */
export const profileBody = (name: string, packUrl: string, packName: string, data: Partial<ProfileData>) =>
  ({ name, packUrl, packName, dataJSON: JSON.stringify(data) });
export type ProfileSummary = { id: number; name: string; packUrl: string; packName: string; badges: number; servers: number; updated: string; look?: Look | null };
export type MappingRow = { name: string; imageURL: string; targets: string[]; candidates: string[]; plate?: Plate };

export type Report = { ok: boolean; message: string; applied: number; plugin: string; at: string; held?: boolean };
/** paused, checkSeconds (0: every minute) and guard are the server's own controls (Connections). */
export type Server = {
  id: number; name: string; profileId: number | null; locked: boolean; lastSeen?: string; report?: Report; pending?: boolean;
  paused?: boolean; checkSeconds?: number; guard?: boolean;
};
export type Pairing = { code: string; name: string; plugin: string; silo: string; ip: string; status: string; requested: string; expires: string };

/** A poster the live preview can show: from Silo (through the plug-in) or a sample. */
export type PosterItem = {
  id: string; server?: string; title: string; year?: number; kind: string;
  series?: string; season?: number; episode?: number; fileName: string; image?: string;
  badges?: Record<string, string>; ratings?: Record<string, number>;
  /** How that server's Silo draws its own poster badges, once its plug-in said so (0.9.33). */
  style?: SiloStyle;
};

/** A user's rating icons: Silo's poster rating badges and the Silo Rating Icons userscript's settings. */
export type RatingIcons = {
  scale: number; modes: Record<string, string>; scales: Record<string, number>;
  certifiedFresh: boolean; certifiedFreshAt: number; verifiedHot: boolean; verifiedHotAt: number;
  mustSee: boolean; mustSeeAt: number; top250: boolean; top250Style: "icon" | "badge";
  /** The title's place on IMDb's popularity chart, JustWatch's streaming charts and among MDBList's most voted, with Reception; on unless false. */
  popularRank?: boolean; streamingRank?: boolean; votedRank?: boolean;
  /** The Metascore in Metacritic's green, yellow or red box, with Reception; on unless false. */
  metaColors?: boolean;
  /** look: the web player's title pages: Silo's own row, or a Reception block like MDBList's. */
  look?: "row" | "reception";
  /** titleBadges: on title pages in the web player, the poster badge images above the ratings, and year, age rating, runtime, seasons and episodes as badges. */
  titleBadges?: "on" | "off";
  /** pageOnly: Studio and Network shown on title pages only: off on posters (no Silo text for a value without an image). */
  pageOnly?: string[];
  /** badgeSize: the badge row's height in Silo's chip heights, 0.8 to 2 (1 = as tall as Silo's chips). */
  badgeSize?: number;
  /** chipSize: the year, age rating and runtime badges' height, the same way (badgeSize when unset). */
  chipSize?: number;
  /** ageBoard: the country put first for age ratings ("us" when unset). Every country's official marks are used; a rating several share (16, PG) goes to the title's production country, then its original language, then this one. A rating with no mark uses the profile's Age rating badge image when that badge is on, else Silo's chip. */
  ageBoard?: string;
  /** addonSites: the Silo addresses BadgARR's add-on runs on; every site when empty. */
  addonSites?: string[];
  /** bigPoster: a larger poster on the web player's movie pages, up to 320px wide instead of 220. */
  bigPoster?: boolean;
  /** christmas: lights and snow on Silo's web player, gold and fireworks on New Year's days, each year from christmasFrom to christmasTo ("12-01"), both included. */
  christmas?: boolean; christmasFrom?: string; christmasTo?: string;
  /** app: badges and scores below the title's logo in Silo's own apps, through BadgARR's Silo proxy; appBadges: which ones. */
  app?: boolean; appBadges?: string[];
  posters: boolean; positions: Record<string, string>; drawn: Record<string, string>;
};
/** GET /api/rating-icons: dir is where the icons are; addon is the add-on's address once saved. */
/** proxy is BadgARR's Silo proxy address when it is set up; proxyMine says it shows this user's icons. */
/** scores: extra ratings (an MDBList key on BadgARR's container): on, from Trakt itself, and for this user's servers. */
export type RatingIconsState = {
  icons: RatingIcons; saved: boolean; addon?: string; updated?: string; dir: string; proxy?: string; proxyMine?: boolean;
  scores?: { on: boolean; trakt: boolean; mine: boolean; traktProblem?: string };
};
