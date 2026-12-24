# How BadgARR and Silo connect

BadgARR has two parts that live in this repository:

- **The website** (Go backend, React web UI, Docker): packs, profiles, badge size, rating badges
  and your Silo servers. Everything you choose is made here.
- **The Silo plug-in** (`plugin/`): installed in Silo. It shows the badges Silo shows now and
  applies what the website chose.

The plug-in always calls out; nothing ever calls in. The website needs no access to Silo, and
Silo needs no open port for BadgARR, unless you choose **Sign in to Silo** on the website (2b): then
the website calls Silo's address once, to set the plug-in up.

```
Silo admin ──approve──▶ Silo          (1) the plug-in signs in to Silo
BadgARR    ──approve──▶ BadgARR site  (2) the plug-in pairs with the website
plug-in ──GET /sync/{token}──▶ site   (3) every minute (a 304 while nothing changed)
plug-in ──POST /sync/{token}/report─▶ (4) how it went
plug-in ──POST /sync/{token}/samples▶ (5) a few posters from Silo, for the live preview
```

## 1. The plug-in signs in to Silo

The plug-in needs Silo's admin API to upload badge images and save the Poster badges. It signs
in the way Silo's TV apps do ([Silo device sign-in](https://github.com/Silo-Server/silo-server/blob/main/docs/architecture/device-login.md)):

1. The admin presses **Connect to Silo** on the plug-in page.
2. The plug-in calls `POST /api/v2/auth/device/start` on its own Silo and shows the eight-digit
   code. The page opens Silo's `/activate?code=…` in a new tab, where the admin, already signed
   in, presses **Approve**.
3. The plug-in polls `POST /api/v2/auth/device/poll` and keeps the token pair in its private
   instance state. It refreshes the pair with `POST /api/v2/auth/refresh`.

Admin routes act as the account's primary profile. If Silo refuses a request without a profile,
the plug-in reads `GET /api/v2/profiles`, picks the primary profile and sends `X-Profile-Id`. A
primary profile with a PIN cannot be used this way: remove the PIN first.

## 2. The plug-in pairs with the website

Pairing gives the plug-in its secret sync link without copying it by hand.

| Call | Who | Body | Answer |
| --- | --- | --- | --- |
| `POST /pair/start` | plug-in | `{"name","plugin","silo"}` | 201 `{"deviceCode","userCode":"1234-5678","verifyUrl","expiresAt","interval":5}` |
| `POST /pair/poll` | plug-in | `{"deviceCode"}` | `{"status":"pending"}`; once approved `{"status":"approved","link","server","profile"}` (the link only once; later polls answer `consumed`, except that the same device gets the same link again within 2 minutes, in case the answer was lost, as long as it is still the server's link); `denied`, `expired`; 404 for an unknown code |
| `GET /api/pair?code=12345678` | signed-in browser | | the request: `code`, `name`, `plugin`, `silo`, `ip`, `requested`, `expires`, `status` |
| `POST /api/pair/approve` | signed-in browser | `{"code","serverId"?,"name","profileId","locked"}` | `{"server"}`: a new server, or `serverId`'s with a new link |
| `POST /api/pair/deny` | signed-in browser | `{"code"}` | `{}` |

`verifyUrl` is `<website>/#/pair?code=12345678`. A request lives 15 minutes.

`<website>` is BadgARR's address when it is set (**Settings › Connections**, or `BADGARR_BASE_URL`). Otherwise it is the address the caller used
to reach the website: the browser for links shown on the website, the plug-in for `verifyUrl`,
the pairing answer's link and the payload's `url`. A proxy on a loopback or private address (or in
`BADGARR_TRUSTED_PROXIES`) may name it with `X-Forwarded-Proto` and `X-Forwarded-Host`. The
address is not part of any revision. Codes and device
codes are stored only as hashes. `/pair/start` and `/pair/poll` are rate-limited per address.

## 2b. Or the website signs in to Silo

**Settings › Connections › Add a Silo server › Sign in to Silo** sets the plug-in up from the website, the
way Silo's own apps (and Moonfin) sign in. The website then calls Silo, once:

| Step | Call to Silo |
| --- | --- |
| Code | `POST /api/v2/auth/device/start`, then `POST /api/v2/auth/device/poll` at Silo's `poll_after` until the admin approves the code on Silo's `/activate` page (the website shows the code and a QR code of `verification_uri_complete`) |
| Or password | `POST /api/v2/auth/login {"username","password"}` |
| Profile | `GET /api/v2/profiles`: admin calls carry the primary profile's `X-Profile-Id` (a primary profile with a PIN is refused) |
| Plug-in | `GET /api/v2/admin/plugins/installations`: the `community.badgarr` installation |
| Keys | a new server here with its sync link, and `POST /api/v2/api-keys {"label"}` for a Silo API key |
| Settings | `PUT /api/v2/admin/plugins/installations/{id}/config {"key":"setup","value":{"badgarr_key","silo_api_key"}}`, which the plug-in takes at once (as **Set up once**) |
| Sign out | `POST /api/v2/auth/logout`, always |

The website's own calls are `POST /api/silo/signin/code`, `/poll`, `/cancel` and `/password`
(signed in). It keeps nothing of Silo's: the session lives for these calls only, and when a step
fails, the server and the API key it made are removed again. Silo's address must be `https://`,
or `http://` on the home network (a private address, a name without a dot, `.local`, `.lan`,
`.home.arpa`, `.internal`). Only an administrator of the website may reach a private address,
like the alert channels.

## 3. The sync link

`GET /sync/{token}` answers a `SyncPayload` (`internal/badgekit/protocol.go`) with an `ETag`
of its revision; the plug-in sends `If-None-Match` and gets 304 while nothing changed. The
revision covers the profile and the server's name, so a rename is a change too. Reports, check-ins
and samples count only while the sync link that sent them is still the server's.

`apply` carries the profile: badge images per Silo value (`assignments`), `badgeSize` (0.45 to
2; absent leaves Silo's size as it is), `ratings` (absent leaves Silo's rating badges as they
are; once the user saves the Rating Icons page they come from there, the same for all the user's
servers, and its web-player settings go to `/rating-icons/{token}.user.js` instead) and `positions` (badge id to `top-left`, `bottom-left`, `bottom-right`, `left-edge` or
`right-edge`; badges not named keep their place) and `look`. `checkSeconds` is 60, so a change made on the
website (**Apply**, **Sync now**) reaches Silo within a minute. `locked` asks the plug-in to
delete the badge images it imported that no badge shows any more, so Silo's 256-image library
does not fill up.

`look` (`{"standard": true, "plate", "border", "shape"}`) asks the plug-in to redraw each badge
image before uploading it: 160 px tall, the FR Glass baseline. An image that is mostly opaque
has its own plate and is only scaled; a transparent logo is drawn at 58% of the height on a
plate. `plate` is `pack` (the badge's own `plate` colours from the pack: Nuvio's `tagColor`,
`borderColor`, `tagStyle`), `glass`, `black`, `white` or `none`; `border` is `pack`, `none`,
`subtle` or `strong`; `shape` is `rounded`, `pill` or `square`. Each assignment may carry
`plate`, so one logo on two plates gives two images. The renderer is
`internal/badgekit/render.go`, shared by the plug-in and the website, so the website's previews
(`GET /api/badge-art?u=&f=&b=&s=&plate=&border=&shape=`, PNG, cached) match Silo exactly.

A badge made on the website (**Make a badge**) has a PNG `data:` URI as its `imageURL` (up to
2 MiB, and at most 8192 pixels on a side and 16 million in all) and its maker settings in `design`, which the plug-in ignores. A picture from a pack, a
logo or a flag is kept in `design` as its address (`pic`), so **Edit** can load it again; an
uploaded picture is not kept. A badge joined from the pack's own badges keeps
`join:<gap>:<address> <address>` there, and one drawn with a creator's template keeps the
template's id in `tpl`. The plug-in uploads it like
any other image, so plug-ins from 0.6 on take it. The editor previews it with
`POST /api/badge-art {"image", "plate", "look"}` (signed in).

On the website, `POST /api/profiles/{id}/apply {"serverIds"}` puts a profile on servers; the
server list's `pending` says a server has not reported the current revision yet, or reported it
failed. The plug-in keeps a report it could not deliver and sends it again with its next check
(also after a 304). Unlinking, or pairing again, stops a check that is still running before it
writes anything more to Silo or the website.

## 4. Posters from Silo

After a good check the plug-in reads Silo's newest movies and episodes
(`GET /api/v2/catalog?type=movie|episode&sort=-added_at&image_size=small`), each title's file
name (`GET /api/v2/catalog/items/{id}/versions`; when Silo does not show it, a name is made from
the title's badge values) and its poster, and posts up to 12 as `SamplesReport`
(`internal/badgekit/samples.go`) to `POST /sync/{token}/samples`. It does so at most every 12
hours, and on **Sync now**. The website keeps the latest set per server and lists them for the
signed-in owner at `GET /api/posters` (images at `GET /api/posters/{server}/{index}`): the live
preview picks from them.

`style` in the same report (`internal/badgekit/posterstyle.go`) is how this Silo draws the poster
badges it makes itself: the ratings with their scores, and a value without an image. It is Silo's
own setting (its poster badges' `preset` and `style`, and `accents`, the colours of single badges).
BadgARR reads it and never changes it; each poster of `GET /api/posters` carries its server's, and
the previews draw those badges with it (`web/src/shared/siloStyle.ts`). Plug-ins before 0.9.33 send
none: the previews then show a plain dark pill.

Without them, the preview offers sample releases (with them, only samples that have a picture). With `TMDB_API_KEY` set, the website also finds
posters for the samples and for typed file names (`GET /api/poster-lookup?q=`).

## 5. Badges in Silo's apps (the Silo proxy)

With `app` on in the admin's Rating Icons, the Silo proxy changes one answer: `GET
/api/v2/catalog/items/{id}` for a movie or series with a `logo_url`, when the request comes from a
Silo app (`X-Silo-Client-Family` `mobile`, `tablet`, `desktop` or `tv`, or the matching
`X-Silo-Device-Platform`; a browser sends `web` and is left alone).

- `logo_url` becomes `/__badgarr/title-logo/<hash>.png`: Silo's logo with the badges below it, or
  on a Mac or TV beside it when it is tall. An app never says which of a title's `versions` is
  picked, so with several the badges are what is right for all of them (`appversions.go`). The hash
  is the picture's, so a changed picture has a new address and apps keep each one for good. A
  picture BadgARR no longer has answers 503, not 404, which the apps would remember.
- `year` and `content_rating` are left out, and `ratings` is an empty list, each only when the
  picture shows it. Silo's `ETag` goes with them. Nothing else changes.
- The badge images come from `/api/v2/settings/values/effective` (the profile's own poster badges)
  or `/api/v2/settings/overlay-config`, asked for with the app's own request headers and kept 2
  minutes. The logo is loaded from Silo, or from its file storage, without a sign-in.
- The app waits at most 2 seconds. After that, or on any error, it gets Silo's answer unchanged; a
  drawing that needed longer is there for the next visit.

`POST /api/rating-icons/app-preview {"icons", "screen", "series"}` (signed in; `screen` is `phone`,
`mac` or `tv`) draws a made-up title the same way for the page's preview.

## The plug-in page's API

All routes are `access: admin` and relative to the plug-in's page.

| Route | Answer |
| --- | --- |
| `GET /` | the page (`plugin/ui/plugin.html`, built from `web/`) |
| `GET /assets/*` | the page's scripts, styles and images |
| `GET /api/title-art/*` | a previewed title's backdrop or logo (`<number>-backdrop`, `<number>-logo`), read from Silo |
| `GET /api/app-pictures/*` | the pictures Silo's apps show for a previewed title, drawn by BadgARR |
| `GET /api/status` | `Status`, below |
| `GET /api/current` | `Current`, below; 412 `{"error"}` while the plug-in cannot reach Silo |
| `GET /api/badge-image/{ref}` | one image of Silo's badge library |
| `POST /api/silo/connect` | starts Silo sign-in: `{"userCode","code","activatePath","expiresAt"}` |
| `POST /api/silo/cancel` | stops a sign-in that is waiting |
| `POST /api/silo/disconnect` | forgets the sign-in |
| `POST /api/badgarr/pair` | `{"url"}` → `{"userCode","verifyUrl","expiresAt"}` |
| `POST /api/badgarr/pair/cancel` | stops a pairing that is waiting |
| `POST /api/badgarr/unlink` | forgets the paired link |
| `POST /api/badgarr/sync` | 202: check the website now and apply |
| `GET /api/jobs/{id}` | progress of a running sync: `state`, `total`, `uploaded`, `log`, `summary`, `error` |

Errors answer `{"error": "…"}` in plain words.

`Status`:

```json
{
  "version": "0.3.0",
  "silo": {
    "method": "session",
    "ok": true,
    "account": "admin",
    "server": "http://127.0.0.1:8090",
    "message": "",
    "images": 24,
    "imageLimit": 256,
    "connect": {"userCode": "1234-5678", "code": "12345678", "activatePath": "/activate?code=12345678",
                "expiresAt": "…", "state": "pending", "message": ""}
  },
  "badgarr": {
    "linked": true, "source": "paired", "server": "Living room", "profile": "Xperience Prism",
    "locked": true, "badgarrUrl": "https://badgarr.example", "badgarrName": "badgarr.example", "revision": "…",
    "lastCheck": "…", "lastApplied": "…", "nextCheck": "…", "ok": true, "message": "Up to date.",
    "running": false, "job": "", "every": 600,
    "warning": "",
    "pair": {"badgarrUrl": "https://badgarr.example", "userCode": "1234-5678",
             "verifyUrl": "https://badgarr.example/#/pair?code=12345678", "expiresAt": "…",
             "state": "pending", "message": ""}
  }
}
```

- `silo.method`: `session` (signed in), `apikey` (Silo API key in the settings) or `""`.
- `silo.connect` and `badgarr.pair` are `null` unless a sign-in or pairing is waiting or just
  failed. `state` is `pending`, `opened` (Silo only: someone opened the code), `denied`,
  `expired` or `failed`.
- `badgarr.source`: `paired`, `settings` (BadgARR key in the settings) or `""`.
- `badgarr.badgarrName`: the website's address as the page shows it, never an IP address: `""` when
  it has no name. `badgarr.badgarrUrl` is the address **Open BadgARR** opens: `""` when only a public IP
  address is known.
- `badgarr.warning`: a problem with the link that does not stop it, such as a plain `http://`
  website address that is not on this machine, or a paired link Silo's storage has not saved
  yet; `""` otherwise.
- The plug-in records the scale of each badge image it uploads (state key `badgarr-scales`), so
  the page shows the size actually applied; older images are measured as before.
- A Silo sign-in remembers the Silo address that issued it, and its tokens go only there. After
  the address changes, `silo.message` asks to press Connect to Silo again.

**Set up once instead:** the plug-in's settings (one form, *Set up once*) take a **BadgARR key**
(the server's sync link, made under Settings › Connections on the website) and a **Silo API key** (an
administrator's). With them the plug-in needs neither the sign-in nor pairing, and they take
precedence over both; `silo.method` is then `apikey` and `badgarr.source` `settings`. The form
also has an optional Silo address, for when the address Silo gives the plug-in is not reachable,
and **Allow badge images from private addresses** (`allow_private_images`, off by default):
without it the plug-in downloads badge images only from public internet addresses.
The settings of 0.3 and 0.4 (`silo.api_key`, `badgarr.link`) are still read.

`GET /api/poster` (`?skip=<title>`) answers a random recent title from Silo with a poster
(`title`, `year`, `kind`, `image`, `badges`, `ratings`); the page's poster preview shows it with that
title's own badge values and scores. For the web player preview beside it the answer also has the
title's age `rating`, `runtime` in minutes, a series' `seasons` and `episodes`, its `scores` by source
(of 100, with `votes`), `iconsDir` (where the rating icons are) and `player`, BadgARR's look.

That look comes from `POST /sync/{token}/player` (`internal/badgekit/player.go`), which the plug-in
asks for each title it previews: `{"rating":"TV-MA","language":"en","countries":["US"]}` answers

```json
{"saved": true, "icons": {"look": "reception", "titleBadges": "on"},
 "age": {"src": "data:image/svg+xml;base64,…", "label": "TV-MA", "title": "…"}}
```

The phone and the TV there show the picture Silo's apps get in place of the title's logo, which BadgARR
draws (`internal/badgekit/apppictures.go`). The plug-in asks `POST /sync/{token}/app` twice. First with
the screens, the title's details as Silo gives them (without the cast) and Silo's poster badge settings,
each as JSON in a string; the answer names
the images it takes from Silo's library: `{"on": true, "need": ["abc.png"]}`. Then again with those
images and the title's logo, as `data:` URIs; the answer has a PNG for each screen:
`{"on": true, "pictures": {"phone": "data:image/png;base64,…"}}`. With badges in Silo's apps turned off,
`on` is false. Plug-ins and websites before 0.9.33 don't have this: the page shows Silo's own look then.

`icons` are the saved Rating Icons (the defaults, with `saved` false, until then) and `age` is the
rating's official mark, left out when it has none. Without an answer, such as from an older website,
the page shows the default look.

`Current`:

```json
{
  "preset": "classic", "level": 1, "size": 1, "imageScale": 1,
  "metrics": {"fontSize": 10, "paddingBlock": 2},
  "style": {"preset": "classic", "shape": "rounded", "background": "#262632e6"},
  "badges": [
    {"id": "resolution", "label": "Resolution", "enabled": true, "position": "top-left",
     "values": [{"key": "2160p", "image": "api/badge-image/abc.webp"}]}
  ],
  "ratings": [
    {"id": "rating_imdb", "label": "IMDb", "enabled": true, "position": "left-edge",
     "image": "api/badge-image/def.webp"}
  ],
  "images": 24, "imageLimit": 256
}
```

`badges` lists every badge of `internal/badgekit` (`BadgeOrder` first), enabled or not, with the
values that have an image. `image` paths are relative to the page.
