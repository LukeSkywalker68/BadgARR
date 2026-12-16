<p align="center"><img src="web/public/logo.svg" width="110" alt="BadgARR logo"></p>

<h1 align="center">BadgARR</h1>

<p align="center">
  Poster badges for <a href="https://github.com/Silo-Server">Silo</a>, managed from one place.<br>
  Named in the spirit of the *arr apps (Sonarr, Radarr…).
</p>

<p align="center">
  <a href="https://github.com/LukeSkywalker68/BadgARR/releases/latest"><img src="https://img.shields.io/github/v/release/LukeSkywalker68/BadgARR?label=release" alt="Latest release"></a>
  <a href="https://github.com/LukeSkywalker68/BadgARR/pkgs/container/badgarr"><img src="https://img.shields.io/badge/docker-ghcr.io%2Flukeskywalker68%2Fbadgarr-2496ED?logo=docker&logoColor=white" alt="Docker image"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-green" alt="MIT licence"></a>
</p>

<p align="center"><img src="docs/images/silo-posters.jpg" width="760" alt="Posters in Silo with badges from BadgARR"></p>

BadgARR is self-hosted. It has two parts:

- **The website** (one Docker image, a Go backend with a React web UI): browse every Nuvio badge
  pack, try packs on your own posters and build **profiles**. A profile holds the badge image
  for each Silo poster-badge value, the badge size and the rating badges.
- **The Silo plug-in** (in `plugin/`): connects Silo to the website and applies the profile you
  picked, within a minute of any change.

**New here? Follow the [step-by-step guide](docs/guide.md)**, with screenshots of every step.

## What it does

- **Every Nuvio badge pack** that [nuviobadges.com](https://nuviobadges.com/) lists, as cards with
  a preview, filters and search. **Apply** sends a pack to Silo in one click.
- **Live preview** on real posters: your own Silo titles (the plug-in sends your newest ones) or
  samples. The pack's own rules run on each file name, so you see exactly which badges light up.
- **Profiles**: BadgARR maps each badge to the Silo value it means (4K → 2160p, Dolby Vision →
  DV, …). Change any of them, set the **badge size** (45% to 200%), **rating badges** (IMDb,
  TMDB, Rotten Tomatoes, with [Kometa's](https://github.com/Kometa-Team/Kometa) logos) and where
  each badge sits on the poster. **Same size for every badge** redraws every badge at one size.
- **Make and edit badges**, after the [FR Badges maker](https://farizmohd70.github.io/FR-Badges/make.html):
  26 looks, 18 fonts, text effects and gradients, plus pictures from any pack, streaming logos,
  1,500 [Phosphor](https://phosphoricons.com/) icons, [flags](https://github.com/lipis/flag-icons)
  or your own image.
- **Badges your pack lacks** (DV + HLG, say), in the pack's own style: join the pack's own
  badges, or draw them with the creator's template. **Make the missing** does a whole section at
  once, like FR Badges' style packs.
- **Studio**: your own set from the [Kingsize](https://github.com/kingsizew/badges) template, in
  seven styles you can recolour.
- **Silo plug-in**: paste two keys once and it syncs by itself every minute. It uploads the
  images, sets the badge size and rating badges, and removes images it no longer uses.

## Screenshots

| Badge packs | A profile |
| --- | --- |
| [![Badge packs](docs/images/packs.png)](docs/images/packs.png) | [![A profile with its poster preview](docs/images/profile.png)](docs/images/profile.png) |
| **Make the missing badges** | **The BadgARR plug-in in Silo** |
| [![Make the missing badges](docs/images/missing.png)](docs/images/missing.png) | [![The BadgARR plug-in page in Silo](docs/images/silo-plugin.jpg)](docs/images/silo-plugin.jpg) |

More in the [guide](docs/guide.md).

## Install

### Docker Compose

This is the whole [`compose.yaml`](compose.yaml):

```yaml
services:
  badgarr:
    image: ghcr.io/lukeskywalker68/badgarr:${BADGARR_TAG:-latest}
    container_name: badgarr
    restart: unless-stopped
    network_mode: ${BADGARR_NETWORK_MODE:-bridge}
    ports:
      - "${BADGARR_PORT:-7979}:7979"
    environment:
      BADGARR_BASE_URL: ${BADGARR_BASE_URL:?Set BADGARR_BASE_URL to the address you open Badgarr at, e.g. http://192.168.1.10:7979}
      BADGARR_SIGNUPS: ${BADGARR_SIGNUPS:-closed}
      BADGARR_ALLOWED_EMAILS: ${BADGARR_ALLOWED_EMAILS:-}
      GITHUB_CLIENT_ID: ${GITHUB_CLIENT_ID:-}
      GITHUB_CLIENT_SECRET: ${GITHUB_CLIENT_SECRET:-}
      GOOGLE_CLIENT_ID: ${GOOGLE_CLIENT_ID:-}
      GOOGLE_CLIENT_SECRET: ${GOOGLE_CLIENT_SECRET:-}
      SMTP_HOST: ${SMTP_HOST:-}
      SMTP_PORT: ${SMTP_PORT:-587}
      SMTP_USER: ${SMTP_USER:-}
      SMTP_PASSWORD: ${SMTP_PASSWORD:-}
      SMTP_FROM: ${SMTP_FROM:-}
      BADGARR_TRUST_PROXY: ${BADGARR_TRUST_PROXY:-0}
      BADGARR_ALLOW_PRIVATE_FETCH: ${BADGARR_ALLOW_PRIVATE_FETCH:-0}
      TMDB_API_KEY: ${TMDB_API_KEY:-}
    volumes:
      - badgarr-data:/data

volumes:
  badgarr-data:
```

On the machine that runs Silo, or any Linux box with Docker:

```bash
mkdir badgarr && cd badgarr
curl -fsSLO https://raw.githubusercontent.com/LukeSkywalker68/BadgARR/main/compose.yaml
curl -fsSL -o .env https://raw.githubusercontent.com/LukeSkywalker68/BadgARR/main/.env.example
nano .env    # set BADGARR_BASE_URL to the address you will open, e.g. http://192.168.1.10:7979
docker compose up -d
```

Open that address and sign in with your email. Until you set up email, the 6-digit code is in the
log:

```bash
docker logs badgarr
```

The first account becomes the admin, and sign-ups then close. Let friends in with
`BADGARR_ALLOWED_EMAILS=a@x.com,b@y.com`, or open sign-ups with `BADGARR_SIGNUPS=open`.

### Dockhand or Portainer

Create a stack from Git:

- Repository: `https://github.com/LukeSkywalker68/BadgARR`
- Branch: `main`
- Compose file: `compose.yaml`

In the stack's environment variables, set at least `BADGARR_BASE_URL`. Mark
`GITHUB_CLIENT_SECRET`, `GOOGLE_CLIENT_SECRET` and `SMTP_PASSWORD` as secrets.

### Connect Silo

1. **Install the plug-in.** In Silo go to **Admin › Plugins › Repositories › Add repository**,
   add this address, then install **BadgARR** from the catalog:

   ```
   https://raw.githubusercontent.com/LukeSkywalker68/BadgARR/silo/repository.json
   ```

   Each release updates it. The release's own copy,
   `https://github.com/LukeSkywalker68/BadgARR/releases/latest/download/repository.json`, works
   too. Add only one of them.
2. **Set it up once.** On BadgARR's **Silo servers** page press **Add a server with a key**, pick
   a profile and copy the **BadgARR key**. In Silo, make an API key for an administrator account.
   Paste both in the plug-in's settings (**Admin › Plugins › BadgARR › Set up once**) and save.

The plug-in applies the profile within seconds, then checks every minute. Silo always calls
BadgARR, never the other way round, so BadgARR needs no access to Silo.

**No keys?** Open **BadgARR** in Silo's admin menu, press **Connect to Silo** and approve the code,
then **Pair with BadgARR**: enter your BadgARR address and approve the code on the website.

### Update

```bash
docker compose pull && docker compose up -d
```

In Dockhand, redeploy the stack. Update the plug-in from Silo's plug-in catalog. Your accounts,
profiles and servers live in the `badgarr-data` volume and are kept.

## Settings

Only `BADGARR_BASE_URL` is required. All of these go in `.env` (or the stack's variables); see
[`.env.example`](.env.example).

| Variable | Meaning |
| --- | --- |
| `BADGARR_BASE_URL` | The address people open. Sign-in callbacks, pairing and sync links use it. |
| `BADGARR_SIGNUPS` | `closed` (default) or `open`. |
| `BADGARR_ALLOWED_EMAILS` | Comma-separated addresses that may sign up while sign-ups are closed. |
| `GITHUB_CLIENT_ID`, `GITHUB_CLIENT_SECRET` | Sign in with GitHub: a [GitHub OAuth app](https://github.com/settings/developers) with the callback `<BASE_URL>/auth/github/callback`. |
| `GOOGLE_CLIENT_ID`, `GOOGLE_CLIENT_SECRET` | Sign in with Google: an [OAuth client](https://console.cloud.google.com/apis/credentials) (Web application) with the redirect URI `<BASE_URL>/auth/google/callback`. |
| `SMTP_HOST`, `SMTP_PORT`, `SMTP_USER`, `SMTP_PASSWORD`, `SMTP_FROM` | Email for sign-in codes (port 587 STARTTLS or 465 TLS). Without it, codes go to the log. |
| `BADGARR_TRUST_PROXY` | `1` behind a reverse proxy or Cloudflare Tunnel. |
| `BADGARR_ALLOW_PRIVATE_FETCH` | `1` to allow packs hosted on your private network. Off by default. |
| `TMDB_API_KEY` | Optional [TMDB](https://www.themoviedb.org/settings/api) key: posters for the sample releases. Posters from your own Silo need no key. |
| `BADGARR_PORT` | The port on the host (default `7979`). |
| `BADGARR_TAG` | The image tag: `latest` (default), a minor version such as `0.9`, or an exact one such as `0.9.2`. |
| `BADGARR_NETWORK_MODE` | The Docker network (default `bridge`). |

## On the internet

BadgARR is built to be public. Sessions are HttpOnly cookies, every change needs the site's own
request header, and sign-in and pairing codes are rate-limited and expire. The server refuses to
download packs from private network addresses, and checks an image's size before decoding it.

Sync links are secrets, so use HTTPS before BadgARR is on the internet. A simple way is a
[Cloudflare Tunnel](https://developers.cloudflare.com/cloudflare-one/connections/connect-networks/)
to `http://badgarr:7979`, with `BADGARR_BASE_URL=https://your.domain` and `BADGARR_TRUST_PROXY=1`.

## Development

| Path | What |
| --- | --- |
| `*.go` | The website's Go backend (standard library HTTP, SQLite). |
| `web/` | The React + TypeScript web UI (Vite): `src/site` the website, `src/plugin` the plug-in page, `src/shared` both. |
| `plugin/` | The Silo plug-in (Go, [Silo plugin SDK](https://github.com/Silo-Server/silo-plugin-sdk)). |
| `internal/badgekit` | What both share: Silo's badge values, rating badges, sizes, image rendering and the sync formats. |
| `docs/connect.md` | How the plug-in, Silo and the website talk. |

```bash
cd web && npm ci && npm run build && cd ..   # builds web/dist and plugin/ui
go test ./...
BADGARR_DATA=./data go run .                 # the website on :7979
cd web && npm run dev                        # the UI with hot reload on :5173, using the API on :7979
make -C plugin dist VERSION=0.0.0-dev        # the plug-in for every platform Silo supports
```

A tag `vX.Y.Z` publishes the Docker image (`ghcr.io/lukeskywalker68/badgarr`) and a GitHub
release with the plug-in and its Silo repository index.

## Credits

Badge images belong to their creators. BadgARR links to them on the creators' own hosts and does
not re-host them.

- The badge maker's drawing code is ported from [FR Badges](https://github.com/farizmohd70/FR-Badges)
  by farizmohd70 (MIT; its notice is in `web/src/site/maker/draw.ts`).
- The pack templates in `web/src/site/maker/templates.ts` are ported from
  [Master System](https://github.com/jayedanik/nuvio-master-badge-system) by jayedanik (MIT, as
  its README states).
- Fonts: Inter, Poppins, Montserrat, Rubik, Space Grotesk, Oswald, Barlow Condensed, Bebas Neue,
  Anton, Playfair Display, Roboto Mono, Geist, Archivo, Noto Sans, Archivo Black, Orbitron,
  Press Start 2P and Rubik Mono One, under the SIL Open Font License 1.1, bundled from
  [Fontsource](https://fontsource.org).
- Icons: [Phosphor](https://phosphoricons.com/) (MIT). Flags:
  [flag-icons](https://github.com/lipis/flag-icons) (MIT). Rating logos:
  [Kometa](https://github.com/Kometa-Team/Kometa).
- Pack badges and FR's streaming logos are not bundled: the one you pick is downloaded from its
  creator's site into your badge.

**Moving from the old "Badgarr" plug-in (`silo-plugin-nuvio-badges`):** uninstall it and remove its
repository in Silo, then install this one. It recognises the old plug-in's badge images and cleans
them up.

MIT licensed.
