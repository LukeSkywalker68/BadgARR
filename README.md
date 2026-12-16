<p align="center"><img src="web/public/logo.svg" width="120" alt="BadgARR logo"></p>

# BadgARR

Poster badges for [Silo](https://github.com/Silo-Server), managed from one place. Named in the
spirit of the \*arr apps (Sonarr, Radarr…).

BadgARR is self-hosted: a **Go backend with a React web UI**, shipped as one **Docker** image,
plus a **Silo plug-in** that lives in this repository too.

- **The website**: browse every Nuvio badge pack, test packs on real release names, and build
  **profiles**. A profile holds the badge image for each Silo poster-badge value, the **badge
  size** and the **rating badges**. Then pick which profile each of your Silo servers shows.
- **The Silo plug-in** (`plugin/`): connects Silo to the website, applies the profile you
  picked, and shows what Silo's posters show right now.

## What the website does

- **Pack gallery**: every pack listed on [nuviobadges.com](https://nuviobadges.com/), as cards
  with a preview, creator, badge and group counts, collection filters, search and sorting.
  **Apply** sends a pack to your Silo servers in one click; **Preview & edit** opens it; click a
  card's address to copy it.
- **Live preview**: see a pack's badges on a real poster: your own Silo titles (the plug-in sends
  a dozen of your newest movies and episodes, with their file names) or sample releases, or test
  any file name. The pack's badge rules run on the file name, so you see exactly which badges
  light up. A poster with no picture gets a drawn cover, never a blank card.
- **Studio**: make your own set from the [Kingsize Fusion Badges](https://github.com/kingsizew/badges)
  template. Pick one of its seven styles (Default colored, Tinted, Colored outline, Solid,
  White, Mono white, Black), recolour its five tiers and special tags, choose the plate's shape
  and border, and **Apply** it to Silo, or **Customize first** in the profile editor.
- **Favorites** and **sign-in**: GitHub, Google, or a 6-digit email code. The first account is
  the admin.
- **Profiles**: open a pack and press **Make a profile**. BadgARR maps each badge to the Silo
  value it means (4K → resolution 2160p, Dolby Vision → hdr DV, …); change any value's badge in
  the profile editor. In the same place:
  - **Badge look**: creators draw their badges at different sizes. With **Same size for every
    badge** on (the default for new profiles), BadgARR redraws every badge image at the size of
    the [FR Glass](https://github.com/farizmohd70/FR-Badges) pack, and puts logos that come
    without a plate of their own (transparent images) on one: the pack's own colours, glass,
    black, white or none, with no, a subtle, a strong or the pack's border, rounded, pill or
    square. The pack page's **As in Silo / Original** switch shows the difference.
  - **Make and edit badges**: when a pack has no badge for a value (FR Neon has none for DV +
    HLG, for example), press **Make** on that value; **Edit** opens a pack's badge or one you
    made. The badge maker follows the
    [FR Badges maker](https://farizmohd70.github.io/FR-Badges/make.html?tab=badge): 26 looks,
    text with a second line and a symbol, 18 fonts, outline, shadow, glow, colours and
    gradients (also for the text, for lettering like FR Neon), gloss, border and shape. Its
    **Picture** tab adds:
    - **Pack badges**: any badge of the 100 or so packs that
      [nuviobadges.com](https://nuviobadges.com/sources.html) lists (Xperience, FR Badges, Badge
      Kit, Badger, Community, Weebzone, Master System), as the whole badge or beside your text.
    - **Logos**: the streaming logos of FR Badges' "Logo Only" set.
    - **Icons**: 1,500 [Phosphor](https://phosphoricons.com/) icons in three weights, drawn in
      the text colour, plus FR's built-in ones.
    - **Flags**: every [flag-icons](https://github.com/lipis/flag-icons) flag, wide or square.
    - **Upload**: your own image, or a badge made in another editor (Badger, Xperience's Badge
      Studio, FR's maker and others are linked under **Other badge editors**).

    - **Pack style**: make a badge the pack lacks in the pack's own look. A combined value
      (DV + HLG) can **join the pack's own badges** side by side, which works for every pack.
      A **creator template** draws your words the way the creator draws their badges:
      [Master System](https://github.com/jayedanik/nuvio-master-badge-system)'s Audiophile VFD
      and Pristine (MIT; ported, with open fonts for its Windows ones). FR Badges packs get
      their FR look.
    - **Make the missing badges**: a section's button that makes every value the pack lacks in
      one go, like FR Badges' [style packs](https://farizmohd70.github.io/FR-Badges/make.html?tab=style):
      joined where the pack has the parts, else the creator's template, else a look, with a
      preview and the words of each.

    A picture can be resized, rounded or cut to a circle, turned one colour (like Badger's
    logo tint) and made brighter or darker. The badge is kept inside the profile, so it needs no
    hosting; Silo gets it on the next sync, at the same size as the rest. A badge you made can go
    on other values too ("Made by you"), and **Download PNG** saves a copy.
  - **Badge size**: from XX small (45%) to XX large (200%), with a live poster preview. From 75%
    up it is Silo's own badge size; smaller sizes redraw the badge images with smaller artwork.
  - **Rating badges**: IMDb, TMDB and Rotten Tomatoes (critics and audience) ratings with
    [Kometa's rating logos](https://github.com/Kometa-Team/Kometa/tree/master/defaults/overlays/images/rating),
    each with its own position.
  - **Places**: put each badge top left, bottom left, bottom right, or on the left or right edge,
    as in Silo. The poster preview follows, with Silo's limits (three per corner, four per edge).
  - **Sync now** saves the profile and sends it to your Silo servers.
- **Silo servers**: connect a server by pairing (below), pick its profile, and see when it last
  synced and what it reported.

Badge images belong to their creators. BadgARR links to them on the creators' own hosts and does
not re-host them.

## Run the website with Docker

On the machine that runs Silo (or any Linux box with Docker):

```bash
mkdir badgarr && cd badgarr
curl -fsSLO https://raw.githubusercontent.com/LukeSkywalker68/BadgARR/main/compose.yaml
curl -fsSL -o .env https://raw.githubusercontent.com/LukeSkywalker68/BadgARR/main/.env.example
nano .env            # set BADGARR_BASE_URL to the address you will open, e.g. http://192.168.1.10:7979
docker compose up -d
```

Open the address, choose **Sign in**, enter your email, and read the code from the log (until
you set up email):

```bash
docker logs badgarr
```

The first account becomes the admin. Sign-ups are then closed; add friends with
`BADGARR_ALLOWED_EMAILS=a@x.com,b@y.com` or open them with `BADGARR_SIGNUPS=open`.

### Dockhand (or Portainer)

Create a stack from Git: repository `https://github.com/LukeSkywalker68/BadgARR`, branch `main`,
compose file `compose.yaml`. In the stack's environment variables set at least
`BADGARR_BASE_URL` (e.g. `http://192.168.1.10:7979`); the others are listed in `.env.example`.
Mark `GITHUB_CLIENT_SECRET`, `GOOGLE_CLIENT_SECRET` and `SMTP_PASSWORD` as secrets.

Update:

```bash
docker compose pull && docker compose up -d
```

Data (accounts, favorites, profiles, servers) lives in the `badgarr-data` Docker volume.

## Connect Silo

1. **Install the plug-in.** In Silo: **Admin › Plugins › Repositories › Add repository**, URL

   ```
   https://raw.githubusercontent.com/LukeSkywalker68/BadgARR/silo/repository.json
   ```

   then install **BadgARR** from the catalog. Each release updates that file (it lives on the
   `silo` branch). The release's own copy, `https://github.com/LukeSkywalker68/BadgARR/releases/latest/download/repository.json`, works too.
2. **Set it up once (quickest).** On BadgARR's **Silo servers** page press **Add a server with a
   key**, pick the profile and copy the **BadgARR key**. In Silo, make an API key for an
   administrator account. Paste both in the plug-in's settings (Admin › Plugins › BadgARR ›
   **Set up once**) and save. The plug-in page never asks you to sign in or pair.

   **Or connect from the plug-in's page:** open **BadgARR** in Silo's admin menu, press
   **Connect to Silo** and **Approve** (Silo's own device sign-in, the one its TV apps use), then
   **Pair with BadgARR**: enter your BadgARR address and approve the same code on the website,
   where you pick the profile. Each approval window closes by itself.

That's it. The plug-in applies the profile within seconds, then checks every minute, so
**Apply** and **Sync now** on the website reach Silo within a minute. It uploads the badge images (redrawn to one size when the profile asks for it), sets the badge size and rating badges, and
removes badge images it no longer uses, so Silo's 256-image library does not fill up. The plug-in
page shows what Silo's posters show now; BadgARR's **Silo servers** page shows each server's
last sync.

Silo calls BadgARR, never the other way round: BadgARR needs no access to Silo.

**Moving from the old "Badgarr" plug-in (`silo-plugin-nuvio-badges`):** uninstall it and remove
its repository in Silo, then follow the steps above. The new plug-in recognises the badge images
the old one imported and cleans them up.

**Updating from BadgARR 0.3 or 0.4:** an API key and a sync link saved in the old settings keep
working; the new **Set up once** form replaces them.

## Settings (.env)

| Variable | Meaning |
| --- | --- |
| `BADGARR_BASE_URL` | Address people open (sign-in callbacks, pairing and sync links use it). |
| `BADGARR_SIGNUPS` | `closed` (default) or `open`. |
| `BADGARR_ALLOWED_EMAILS` | Comma-separated addresses that may sign up while closed. |
| `GITHUB_CLIENT_ID` / `GITHUB_CLIENT_SECRET` | [GitHub OAuth app](https://github.com/settings/developers); callback `<BASE_URL>/auth/github/callback`. |
| `GOOGLE_CLIENT_ID` / `GOOGLE_CLIENT_SECRET` | [Google OAuth client](https://console.cloud.google.com/apis/credentials) (Web application); redirect URI `<BASE_URL>/auth/google/callback`. |
| `SMTP_HOST`, `SMTP_PORT`, `SMTP_USER`, `SMTP_PASSWORD`, `SMTP_FROM` | Email for sign-in codes (port 587 STARTTLS or 465 TLS). |
| `BADGARR_TRUST_PROXY` | `1` behind a reverse proxy or Cloudflare Tunnel. |
| `BADGARR_ALLOW_PRIVATE_FETCH` | `1` to allow packs hosted on your private network (off by default). |
| `TMDB_API_KEY` | Optional. A [TMDB](https://www.themoviedb.org/settings/api) API key or read access token: posters for the sample releases and for file names you type in the live preview. Posters from your own Silo need no key. |

## Putting it on the internet

BadgARR is built to be public: sessions are HttpOnly cookies, every change needs the site's own
request header, sign-in and pairing codes are rate-limited and expire, and the server refuses to
download packs from private network addresses. Sync links are secrets, so use HTTPS before
BadgARR is on the internet. A simple way is a
[Cloudflare Tunnel](https://developers.cloudflare.com/cloudflare-one/connections/connect-networks/)
to `http://badgarr:7979`, with `BADGARR_BASE_URL=https://your.domain` and `BADGARR_TRUST_PROXY=1`.

## Development

| Path | What |
| --- | --- |
| `*.go` | the website's Go backend (standard library HTTP, SQLite) |
| `web/` | the React + TypeScript web UI (Vite): `src/site` the website, `src/plugin` the plug-in page, `src/shared` both |
| `plugin/` | the Silo plug-in (Go, [Silo plugin SDK](https://github.com/Silo-Server/silo-plugin-sdk)) |
| `internal/badgekit` | what both share: Silo's badge values, rating badges, sizes and the sync/pairing formats |
| `docs/connect.md` | how the plug-in, Silo and the website talk |

```bash
cd web && npm ci && npm run build && cd ..   # builds web/dist and plugin/ui
go test ./...
BADGARR_DATA=./data go run .                 # the website on :7979
cd web && npm run dev                        # UI with hot reload on :5173, proxying the API to :7979
make -C plugin dist VERSION=0.0.0-dev        # plug-in binaries for every platform Silo supports
```

A tag `vX.Y.Z` publishes the Docker image (`ghcr.io/lukeskywalker68/badgarr`) and a GitHub release
with the plug-in and its Silo repository index.

MIT licensed.

The badge maker's drawing code is ported from [FR Badges](https://github.com/farizmohd70/FR-Badges)
by farizmohd70 (MIT; its notice is in `web/src/site/maker/draw.ts`). Its fonts (Inter, Poppins,
Montserrat, Rubik, Space Grotesk, Oswald, Barlow Condensed, Bebas Neue, Anton, Playfair Display,
Roboto Mono, and Badge Kit's and Weebzone's Geist, Archivo, Noto Sans, Archivo Black, Orbitron,
Press Start 2P and Rubik Mono One) are under the SIL Open Font License 1.1, bundled from
[Fontsource](https://fontsource.org). Its icons are [Phosphor](https://phosphoricons.com/) (MIT)
and its flags [flag-icons](https://github.com/lipis/flag-icons) (MIT), both bundled at build
time. Pack badges and FR's logos are not bundled: they stay on their creators' sites, and the
one you pick is downloaded from there into your badge. The pack templates in
`web/src/site/maker/templates.ts` are ported from
[Master System](https://github.com/jayedanik/nuvio-master-badge-system) by jayedanik (MIT, as its
README states).
