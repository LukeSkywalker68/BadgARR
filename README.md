<p align="center"><img src="docs/images/logo-animated.svg" width="130" alt="BadgARR logo: Captain Badger, a pirate badger with a play button for an eye"></p>

<h1 align="center">BadgARR</h1>

<p align="center">Poster badges for <a href="https://github.com/Silo-Server">Silo</a>, managed from one place.</p>

<p align="center">
  <a href="https://github.com/LukeSkywalker68/BadgARR/releases/latest"><img src="https://img.shields.io/github/v/release/LukeSkywalker68/BadgARR?label=release" alt="Latest release"></a>
  <a href="https://github.com/LukeSkywalker68/BadgARR/pkgs/container/badgarr"><img src="https://img.shields.io/badge/docker-ghcr.io%2Flukeskywalker68%2Fbadgarr-2496ED?logo=docker&logoColor=white" alt="Docker image"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-green" alt="MIT licence"></a>
  <a href="go.mod"><img src="https://img.shields.io/badge/go-1.26%2B-00ADD8?logo=go&amp;logoColor=white" alt="Go 1.26+"></a>
  <a href="web/package.json"><img src="https://img.shields.io/badge/react-19-61DAFB?logo=react&amp;logoColor=black" alt="React 19"></a>
  <a href="https://sonarcloud.io/summary/new_code?id=LukeSkywalker68_BadgARR"><img src="https://sonarcloud.io/api/project_badges/measure?project=LukeSkywalker68_BadgARR&amp;metric=alert_status" alt="Quality Gate Status"></a>
  <a href="https://codecov.io/gh/LukeSkywalker68/BadgARR"><img src="https://codecov.io/gh/LukeSkywalker68/BadgARR/graph/badge.svg" alt="Codecov test coverage"></a>
  <a href="https://snyk.io"><img src="https://snyk.io/test/github/LukeSkywalker68/BadgARR/badge.svg" alt="Snyk security: monitored"></a>
  <a href="https://github.com/LukeSkywalker68/BadgARR/pulls?q=is%3Apr+reviewed-by%3Acoderabbitai%5Bbot%5D"><img src="https://img.shields.io/coderabbit/prs/github/LukeSkywalker68/BadgARR?labelColor=171717&amp;color=FF570A&amp;label=CodeRabbit+Reviews&amp;logo=coderabbit&amp;logoColor=FF570A" alt="CodeRabbit Reviews"></a>
  <a href="https://macroscope.com"><img src="https://img.shields.io/badge/Reviewed_by-Macroscope-171717" alt="Reviewed by Macroscope"></a>
  <a href="https://github.com/features/copilot"><img src="https://img.shields.io/badge/Reviewed_by-GitHub_Copilot-181717?logo=githubcopilot&amp;logoColor=white" alt="Reviewed by GitHub Copilot"></a>
</p>

> [!WARNING]
> **BadgARR is beta software.** It is still changing quickly: expect bugs, and possibly a
> breaking change before 1.0. The plug-in only changes Silo's poster-badge settings and badge
> images, never your media. Still, note your badge settings in Silo
> (**Admin › Server › Appearance › Poster badges**) before you apply your first profile, and
> back up the `badgarr-data` volume.

<p align="center"><img src="docs/images/badgarr.webp" width="100%" alt="BadgARR in 19 seconds: badges appear on a wall of posters in Silo, a movie's scores fill one row, and one badge pack after another is tried on the same posters"></p>

## What is BadgARR?

BadgARR is a self-hosted companion for Silo that puts badge packs on your posters: 4K, Dolby
Vision, Atmos, ratings and the rest. You pick a pack, see it on your own posters, change what you
like, and BadgARR keeps your Silo servers in step with it.

It has two parts:

- **The website**: one Docker image with a Go backend and a React web UI. Browse badge packs,
  build **profiles** and make the badges a pack lacks.
- **The Silo plug-in** (in [`plugin/`](plugin)): connects Silo to the website and applies the
  profile you picked, within a minute of any change.

BadgARR is an independent project, named in the spirit of the \*arr apps. It is not affiliated
with Silo, nuviobadges.com, the badge creators, or the Sonarr and Radarr projects.

**New here? Follow the [step-by-step guide](docs/guide.md)**, with screenshots of every step.

## Key Features

### Badge packs

- **Every Nuvio badge pack** that [nuviobadges.com](https://nuviobadges.com/) lists, from Xperience,
  FR Badges, Badge Kit, Badger, Weebzone, Master System and the community, with filters and search.
- **Live preview** on real posters: your own newest Silo titles, samples, or any file name you
  type. The pack's own rules run on the file name, so you see exactly which badges light up.
- **One-click Apply**: send a pack to your Silo servers straight from its card.

### Profiles

- **Value mapping**: each badge is matched to the Silo value it means (4K → 2160p, Dolby Vision →
  DV, …), and you can change any of them.
- **More than file details**: Silo's **Age rating**, **Language**, **Studio**, **Network** and
  **Show status** badges take images too. Studio and Network list your own library's studios and
  networks, most titles first (the plug-in reads them from Silo); **Make the missing** draws them
  with each company's logo from TMDB (with a TMDB key), languages with their flag, and the rest
  in the pack's look. A pack's own streaming-service badges (Netflix, Max / HBO Max, Disney+, …)
  go on the matching networks and studios by name. Silo keeps up to 32 images a badge; other
  values keep Silo's text badge, or, with **Hide values without an image**, show nothing (BadgARR
  gives your library's other common values an invisible image).
- **Badge size** from 45% to 200%, and **Same size for every badge** to redraw a whole pack at one
  size.
- **Rating Icons**, one set for all your Silo servers, with the options of
  [Silo Rating Icons](https://github.com/jonatronnn/silo-rating-icons): for IMDb, TMDB, Rotten
  Tomatoes (critics and audience), Metacritic, Letterboxd, Trakt and TheTVDB, the official logo,
  the icon mdblist.com uses, text or nothing, each at its own size; Certified Fresh, Verified Hot,
  Metacritic Must-See and the IMDb Top 250 rank. IMDb, TMDB and Rotten Tomatoes go on Silo's
  posters in every Silo app; the rest is for Silo's web player, where a small BadgARR add-on loads
  your choices into the Silo Rating Icons userscript, and, turned on, for the title pages of
  [Silo's own apps](#badges-and-scores-in-silos-apps). Metacritic, Letterboxd and Trakt scores come
  from the [Extra Ratings](https://github.com/jonatronnn/silo-extra-ratings) plug-in.
- **Placement**: put each group of badges in a corner or on an edge of the poster.
- **Badges on title pages**: in Silo's web player, the year (an episode's air date), runtime and a
  series' season and episode counts become badges with a calendar, a clock, layers and a play button, Common Sense's suggested age one with a grown-up and a child (for profiles that show it in Silo), the age rating its official mark (MPA, TV Parental Guidelines, ClassInd,
  BBFC, FSK, MTRCB, KMRB, CBFC and more: 40 countries, with the title's own country deciding a rating
  several share; a rating with no mark uses your profile's Age rating badge image when that badge
  is on), and right above the ratings
  sit the badge images your profile gives the title's values (4K DV, Atmos, its studio or
  network), the same ones your posters use, for the edition or version picked on the page; Silo's
  2160P and DD+ ATMOS chips step aside for them. Show or hide them, and size the year, rating and runtime and the badge row each on its own
  (1x is as tall as Silo's chips), on **Rating Icons**, whose preview shows them with your badges.
  Studio and Network can be shown on title pages only: off on posters, so Silo never shows their
  text, with their logos in the badge row.
- **Logs** (Settings › Logs): what went wrong, in one place: each Silo server's plug-in lines, the requests that
  failed in your browser (naming a firewall such as CrowdSec when it refused one), and, for admins,
  BadgARR's own lines. Keys, sign-in codes, sync links and email names are hidden. Filter, search
  and fold repeats; copy or download them, or make a **Support bundle** (.zip) for a bug report.
- **Profiles you can move**: export a profile as a file, import it on any BadgARR, or duplicate it;
  **Badge coverage** shows how much of your library's studios, networks, languages and age
  ratings have an image.
- **Settings**: a setup checklist, a note when a server's plug-in is out of date, a username you
  can sign in with, the browsers signed in to your account (sign any out), and **Alerts** to ntfy,
  Pushover, Discord, a webhook or Healthchecks when a server goes quiet or a sync fails.
- **Connections** (Settings › Connections): your Silo servers with their own controls (pause, check
  interval, a guard against syncs that would remove most badges). An admin also sets up here,
  with a test and without touching Docker, the MDBList, Trakt and TMDB keys, BadgARR's own
  address, Silo's address, email (SMTP, Gmail included) and sign-in with Google, GitHub or
  OpenID Connect.
- **Sync now preview**: what a sync changes on each server before it goes.
- **History**: each save that changes a profile keeps the version before it (the newest 30). Compare
  one with now, on a poster and badge by badge, go back to it, or keep it as a profile of its own.
- **Badge order**: which badge is on top, in the middle and at the bottom where badges share a
  corner or an edge, set per profile with the poster preview following it.
- **On or off in Silo**: each badge can be turned on or off from the profile (**In Silo**), and
  so can Silo's badges that take no images (Year, Runtime, Request status, Subtitles, …).

### Making badges

- **Badge maker**, after the [FR Badges maker](https://farizmohd70.github.io/FR-Badges/make.html):
  26 looks, 18 fonts, text effects and gradients.
- **Pictures** on any badge: a badge from another pack, a streaming logo, 1,500
  [Phosphor](https://phosphoricons.com/) icons, [flags](https://github.com/lipis/flag-icons) or your
  own image.
- **Missing badges in the pack's style**: join the pack's own badges (Dolby Vision + HLG), or draw
  them with the creator's template. **Make the missing** fills a whole section at once, in colours
  you pick if you like, and **Recolour** draws the made badges again in new colours.
- **Studio**: a set of your own from the [Kingsize](https://github.com/kingsizew/badges) template,
  in seven styles you can recolour.

### Silo plug-in

- **Sign in to Silo from BadgARR**, like Silo's apps: approve a code (or scan its QR code) on Silo's
  activate page, or use your Silo administrator's password. BadgARR sets the plug-in up and signs
  out again, keeping neither.
- **Set up once**: or paste a BadgARR key and a Silo API key by hand, and you are never asked again.
- **Syncs by itself** every minute: uploads the images, sets the badge size and rating badges,
  and removes images it no longer uses.
- **No keys? Pair instead** with two short codes, using Silo's own device sign-in.
- **Silo calls BadgARR**, never the other way round, so BadgARR needs no access to your Silo.
- **Extra ratings (optional)**: with an MDBList API key on BadgARR's container, the plug-in gives
  Silo IMDb, Rotten Tomatoes, Metacritic, Letterboxd, Trakt and Roger Ebert scores. See [Extra ratings](#extra-ratings).

### Accounts

- Sign in with an **email code**, a **password**, **GitHub**, **Google** or your own **single
  sign-on** (Authentik, Authelia, Pocket ID, Keycloak…), with optional **two-step sign-in** (an
  authenticator app, plus recovery codes).
- **Backups**: a nightly copy of BadgARR's database (the newest few kept), made by hand too,
  downloaded and restored, with a safety copy first.
- **Two designs** for the website, **Classic** and **New** (packs shown like films, on your own
  posters), each with a **light** and a **dark** theme, or the device's.
- The first account is the admin. **Invite friends** by link, email or invite code; they sign up with a
  username, email and password, and confirm their address. Each account keeps its own profiles and
  servers.

## Screenshots

### In Silo

<table>
  <tr>
    <td colspan="2"><b>Posters in a library</b><br><a href="docs/images/silo-library.jpg"><img src="docs/images/silo-library.jpg" alt="Three rows of posters in Silo, each with badges for resolution, HDR, audio, source, container and ratings"></a></td>
  </tr>
  <tr>
    <td width="72%" valign="top"><b>A series in the web player</b><br><a href="docs/images/silo-series.jpg"><img src="docs/images/silo-series.jpg" alt="A series in Silo's web player: Metacritic's Must-Watch, the ranks, and badges on every episode"></a></td>
    <td width="28%" valign="top"><b>Silo's iPhone app</b><br><a href="docs/images/silo-app.jpg"><img src="docs/images/silo-app.jpg" alt="A movie in Silo's iPhone app: year, age rating, 4K, HDR and studio badges below the title, then the scores"></a></td>
  </tr>
</table>

### In BadgARR

| The Packs page | A pack, tried on a file name |
| --- | --- |
| [![The Packs page](docs/images/home.png)](docs/images/home.png) | [![A pack's live preview on a typed file name](docs/images/pack.png)](docs/images/pack.png) |
| **A profile** | **Rating Icons** |
| [![A profile with its poster preview](docs/images/profile.png)](docs/images/profile.png) | [![The Rating Icons page with the Reception look](docs/images/ratings.png)](docs/images/ratings.png) |
| **Studio and network logos** | **Make the missing badges** |
| [![Studio and Network in a profile: Kometa's studio logos, and the pack's streaming badges for the networks](docs/images/networks.png)](docs/images/networks.png) | [![Make the missing badges: languages with their flags](docs/images/missing.png)](docs/images/missing.png) |
| **Connections** | **Invitations** |
| [![Settings, Connections: Silo servers, ratings, addresses, email and sign-in](docs/images/connections.png)](docs/images/connections.png) | [![Settings, Invitations: invited people and invite codes](docs/images/invitations.png)](docs/images/invitations.png) |
| **The New design: packs** | **The New design: a profile** |
| [![The Packs page in the New design: a pack's badges on a stack of posters, and rows of packs](docs/images/design-start.jpg)](docs/images/design-start.jpg) | [![A profile in the New design: its parts, the badges and the preview side by side](docs/images/design-profile.png)](docs/images/design-profile.png) |

### The plug-in in Silo

<a href="docs/images/silo-plugin.jpg"><img src="docs/images/silo-plugin.jpg" alt="The BadgARR plug-in's page in Silo: both connections, the last sync, and a title's poster and web player previews"></a>

Posters, logos and artwork in the pictures belong to their owners.

More in the [guide](docs/guide.md).

## Roadmap

No dates, and priorities can change. Feature requests and votes on
[GitHub issues](https://github.com/LukeSkywalker68/BadgARR/issues) help decide what comes next.

**In progress**

- Testing on real Silo servers on the way to 1.0

**Planned**

- More creators' templates for **Make the missing**, starting with Badge Kit's looks

## Getting Started

Docker is the supported way to run the website. The image is built for `linux/amd64` and
`linux/arm64`, so it runs on most servers, NAS boxes and a Raspberry Pi. The Silo plug-in installs
from Silo itself (see [Connect Silo](#connect-silo)).

### Docker

Pull the image:

```bash
docker pull ghcr.io/lukeskywalker68/badgarr:latest
```

Image tags:

| Tag | What it is |
| --- | --- |
| `latest` | The newest release. |
| `0.9` | The newest `0.9.x` release. |
| `0.9.3` | One exact release. |
| `develop` | Built from the `develop` branch: the next release while it is being worked on. For testing. |
| `edge` | Built from every change on `main`, before it is tagged. |

Run it:

```bash
docker run -d \
  --name badgarr \
  -p 7979:7979 \
  -v badgarr-data:/data \
  --restart unless-stopped \
  ghcr.io/lukeskywalker68/badgarr:latest
```

Then open `http://<your-server-ip>:7979`. BadgARR builds its links (sync, pairing, sign-in) from
the address you open it at, so there is no IP address or port to set. To fix one address, such as
your domain, add `-e BADGARR_BASE_URL=https://badges.example.com`.

> [!NOTE]
> The image runs as a non-root user (UID `65532`) and has no shell. A named volume such as
> `badgarr-data` works as it is. To keep the data in a host folder instead, make the folder first
> and give it to that user, or BadgARR cannot write to it:
>
> ```bash
> mkdir -p /path/to/badgarr-data && sudo chown 65532:65532 /path/to/badgarr-data
> ```
>
> Then use `-v /path/to/badgarr-data:/data`. `docker ps` shows the container as `healthy` once
> it is ready.

### Docker Compose

```bash
mkdir badgarr && cd badgarr
curl -fsSLO https://raw.githubusercontent.com/LukeSkywalker68/BadgARR/main/compose.yaml
curl -fsSL -o .env https://raw.githubusercontent.com/LukeSkywalker68/BadgARR/main/.env.example
nano .env    # optional: every setting has a default
docker compose up -d
```

Or paste the whole `compose.yaml` yourself. Every setting has a default, so it works without a `.env`:

```yaml
services:
  badgarr:
    image: ghcr.io/lukeskywalker68/badgarr:${BADGARR_TAG:-latest}
    container_name: badgarr
    restart: unless-stopped
    network_mode: ${BADGARR_NETWORK_MODE:-bridge}
    ports:
      - "${BADGARR_PORT:-7979}:7979"
      # Silo through BadgARR, with the rating icons (only once BadgARR has Silo's address).
      - "${BADGARR_SILO_PROXY_PORT:-7980}:7980"
    # Lets BadgARR reach a Silo published on this host:
    # http://host.docker.internal:<Silo's port>.
    extra_hosts:
      - "host.docker.internal:host-gateway"
    environment:
      BADGARR_BASE_URL: ${BADGARR_BASE_URL:-}
      BADGARR_SIGNUPS: ${BADGARR_SIGNUPS:-closed}
      BADGARR_ALLOWED_EMAILS: ${BADGARR_ALLOWED_EMAILS:-}
      GITHUB_CLIENT_ID: ${GITHUB_CLIENT_ID:-}
      GITHUB_CLIENT_SECRET: ${GITHUB_CLIENT_SECRET:-}
      GOOGLE_CLIENT_ID: ${GOOGLE_CLIENT_ID:-}
      GOOGLE_CLIENT_SECRET: ${GOOGLE_CLIENT_SECRET:-}
      BADGARR_OIDC_ISSUER: ${BADGARR_OIDC_ISSUER:-}
      BADGARR_OIDC_CLIENT_ID: ${BADGARR_OIDC_CLIENT_ID:-}
      BADGARR_OIDC_CLIENT_SECRET: ${BADGARR_OIDC_CLIENT_SECRET:-}
      BADGARR_OIDC_NAME: ${BADGARR_OIDC_NAME:-}
      SMTP_HOST: ${SMTP_HOST:-}
      SMTP_PORT: ${SMTP_PORT:-587}
      SMTP_USER: ${SMTP_USER:-}
      SMTP_PASSWORD: ${SMTP_PASSWORD:-}
      SMTP_FROM: ${SMTP_FROM:-}
      SMTP_ALLOW_PLAINTEXT: ${SMTP_ALLOW_PLAINTEXT:-0}
      BADGARR_TRUST_PROXY: ${BADGARR_TRUST_PROXY:-0}
      BADGARR_TRUSTED_PROXIES: ${BADGARR_TRUSTED_PROXIES:-}
      BADGARR_ALLOW_PRIVATE_FETCH: ${BADGARR_ALLOW_PRIVATE_FETCH:-0}
      TMDB_API_KEY: ${TMDB_API_KEY:-}
      BADGARR_SILO_URL: ${BADGARR_SILO_URL:-}
      BADGARR_SILO_PROXY_URL: ${BADGARR_SILO_PROXY_URL:-}
      MDBLIST_API_KEY: ${MDBLIST_API_KEY:-}
      TRAKT_CLIENT_ID: ${TRAKT_CLIENT_ID:-}
    volumes:
      - badgarr-data:/data

volumes:
  badgarr-data:
```

### Dockhand or Portainer

Create a stack from Git:

- Repository: `https://github.com/LukeSkywalker68/BadgARR`
- Branch: `main`
- Compose file: `compose.yaml`

No environment variables are needed. If you add `GITHUB_CLIENT_SECRET`, `GOOGLE_CLIENT_SECRET`,
`BADGARR_OIDC_CLIENT_SECRET` or `SMTP_PASSWORD`, mark them as secrets.

### First sign-in

Open BadgARR (`http://<your-server-ip>:7979`, or your domain) and sign in with your email address. Until you set up email (the
`SMTP_` settings), the 6-digit code is written to the log:

```bash
docker logs badgarr
```

The first account becomes the admin, and sign-ups then close. Invite friends under
**Settings › Invitations** ([how](docs/guide.md#invite-people)), or open sign-ups to everyone with
`BADGARR_SIGNUPS=open`.

In **Settings › Security** you can then set a **password** (sign in with your email or username
and it, instead of waiting for a code) and turn on **two-step sign-in** with an authenticator app.
Lost both the app and the recovery codes? On the server:

```bash
docker exec badgarr /badgarr two-step-off you@example.com
```

### Connect Silo

1. **Install the plug-in.** In Silo, go to **Admin › Plugins › Repositories › Add repository**,
   add this address, then install **BadgARR** from the catalog:

   ```
   https://raw.githubusercontent.com/LukeSkywalker68/BadgARR/main/repository.json
   ```

   Every release updates it. The release's own copy,
   `https://github.com/LukeSkywalker68/BadgARR/releases/latest/download/repository.json`, works
   too. Add only one of them.
2. **Sign in to Silo from BadgARR.** Under **Settings › Connections**, press **Add a Silo server** › **Sign in to Silo**,
   enter your Silo's address and approve the code BadgARR shows on Silo's activate page (or use
   your Silo administrator's password). BadgARR makes the keys, saves them in the plug-in's
   settings and signs out.

   **Or set it up once by hand.** Under **Settings › Connections**, press **Add a Silo server** › **With a key**, pick
   a profile and copy the **BadgARR key**. In Silo, make an API key for an administrator account.
   Paste both in the plug-in's settings (**Admin › Plugins › BadgARR › Set up once**) and save.
   The same form has **Allow badge images from private addresses**: leave it off unless your
   badge images are hosted on your own network.

The plug-in applies the profile within seconds, then checks every minute.

**No keys?** Open **BadgARR** in Silo's admin menu, press **Connect to Silo** and approve the code,
then **Pair with BadgARR**: enter your BadgARR address and approve the code on the website.

### Update

```bash
docker compose pull && docker compose up -d
```

In Dockhand, redeploy the stack. Update the plug-in from Silo's plug-in catalog. Accounts,
profiles and servers live in the `badgarr-data` volume and are kept. What each version
brings is in the [change log](CHANGELOG.md).

### Settings

Every setting is optional. An admin sets up most of them on the website, under **Settings ›
Connections**: BadgARR's address, Silo's address, email, sign-in with Google, GitHub or OpenID
Connect, and the MDBList, Trakt and TMDB keys. Each is tested before it is saved and works at once,
without a restart.

They can also go in `.env` (or the stack's variables); see [`.env.example`](.env.example). What is
saved on the website is used instead of Docker's, a whole group at a time (all of email, say), and
**Remove** goes back to Docker's. Secrets saved on the website are kept in BadgARR's database, so
its backups hold them too; they are never shown again.

If something saved there keeps you out, such as a wrong address, go back to Docker's settings:

```bash
docker exec badgarr badgarr settings-reset address
```

```bash
docker restart badgarr
```

The other groups are `silo`, `smtp`, `google`, `github` and `oidc`; with no group it resets all of
them.

| Variable | Meaning |
| --- | --- |
| `BADGARR_BASE_URL` | Optional. One fixed address, such as `https://badges.example.com`. Empty (default): the address you open BadgARR at is used for sync links, pairing and sign-in callbacks. Set it for GitHub or Google sign-in, when a proxy hides the address, or so the plug-in's page in Silo shows BadgARR's name. |
| `BADGARR_SIGNUPS` | `closed` (default): only people with an invitation can sign up. `open`: anyone can. |
| `BADGARR_ALLOWED_EMAILS` | Comma-separated addresses that may join without an invitation while sign-ups are closed, by signing in with an email code. |
| `GITHUB_CLIENT_ID`, `GITHUB_CLIENT_SECRET` | Sign in with GitHub: a [GitHub OAuth app](https://github.com/settings/developers) with the callback `<your address>/auth/github/callback`. |
| `GOOGLE_CLIENT_ID`, `GOOGLE_CLIENT_SECRET` | Sign in with Google: an [OAuth client](https://console.cloud.google.com/apis/credentials) (Web application) with the redirect URI `<your address>/auth/google/callback`. |
| `BADGARR_OIDC_ISSUER`, `BADGARR_OIDC_CLIENT_ID`, `BADGARR_OIDC_CLIENT_SECRET` | Single sign-on with an OpenID Connect provider (Authentik, Authelia, Pocket ID, Keycloak…): its issuer address, and a client with the redirect URI `<your address>/auth/oidc/callback` and the scopes `openid email profile`. The secret is empty for a public client. |
| `BADGARR_OIDC_NAME`, `BADGARR_OIDC_SCOPES` | The sign-in button's name (“Continue with Authentik”; default “single sign-on”), and the scopes (default `openid email profile`). |
| `BADGARR_OIDC_TRUST_EMAIL` | `1` to accept addresses the provider marks as not verified. Off by default: such an address does not sign in to the account that has it. |
| `SMTP_HOST`, `SMTP_PORT`, `SMTP_USER`, `SMTP_PASSWORD`, `SMTP_FROM` | Email for sign-in codes (port 587 STARTTLS or 465 TLS). Without it, codes go to the log. |
| `SMTP_ALLOW_PLAINTEXT` | `1` to allow a relay on another machine that offers no STARTTLS. Off by default: codes are never sent unencrypted. |
| `BADGARR_TRUST_PROXY` | `1` behind a reverse proxy or Cloudflare Tunnel. The forwarded address is believed only from a trusted proxy. |
| `BADGARR_TRUSTED_PROXIES` | The proxies' addresses or ranges, comma-separated, such as `172.18.0.5`. Default: any loopback or private address. |
| `BADGARR_ALLOW_PRIVATE_FETCH` | `1` to allow packs hosted on your private network. Off by default. |
| `TMDB_API_KEY` | Optional [TMDB](https://www.themoviedb.org/settings/api) key: posters for the sample releases, and the logos for Studio and Network badges. Posters from your own Silo need no key. |
| `BADGARR_SILO_URL` | Optional: Silo's address as BadgARR reaches it, such as `http://host.docker.internal:8080` when Silo is published on the same host. Set, BadgARR also serves Silo's web player on port 7980 with the [rating icons](#rating-icons-in-silos-web-player) added. |
| `BADGARR_SILO_PROXY_URL` | Optional: that proxy's address as people open it (behind HTTPS, for example), shown on the Rating Icons page. Default: this site's address with port 7980. |
| `BADGARR_SILO_PROXY_PORT` | The host port for that proxy (default `7980`). |
| `MDBLIST_API_KEY` | Optional [MDBList](https://mdblist.com/preferences/) API key: turns on [extra ratings](#extra-ratings) for the Silo servers of this BadgARR's admins. |
| `TRAKT_CLIENT_ID` | Optional [Trakt app](https://trakt.tv/oauth/applications/new) Client ID: Trakt scores from Trakt itself instead of MDBList's copy. |
| `BADGARR_PORT` | The port on the host (default `7979`). |
| `BADGARR_TAG` | The image tag (default `latest`); see the image tags under [Docker](#docker). |
| `BADGARR_NETWORK_MODE` | The Docker network (default `bridge`). |

### On the internet

BadgARR is built to be public, but sync links are secrets, so put it behind HTTPS first. A simple
way is a [Cloudflare Tunnel](https://developers.cloudflare.com/cloudflare-one/connections/connect-networks/)
to `http://badgarr:7979`, with `BADGARR_TRUST_PROXY=1`. Any reverse proxy works the same way. If
the proxy is not on the same Docker network or machine, list its address in
`BADGARR_TRUSTED_PROXIES`.

BadgARR learns the `https://your.domain` address from the proxy (`X-Forwarded-Proto`, and the
`Host` or `X-Forwarded-Host` header). If links show the proxy's inner address instead, such as
`http://badgarr:7979`, set `BADGARR_BASE_URL=https://your.domain`.

Until BadgARR has HTTPS, the plug-in page in Silo shows a warning that the link is plain `http`.

## Building from Source

You need [Go 1.26.12 or newer](https://go.dev/dl/) and [Node.js 22](https://nodejs.org/) with npm.

```bash
# Get the code
git clone https://github.com/LukeSkywalker68/BadgARR.git
cd BadgARR

# Build the web UI (the website's and the plug-in page's)
cd web && npm ci && npm run build && cd ..

# Test and build the website
go test ./...
go build -o badgarr .

# Run it on :7979
BADGARR_DATA=./data ./badgarr
```

More commands:

```bash
docker build -t badgarr .                   # the Docker image
cd web && npm run dev                       # the UI with hot reload on :5173, using the API on :7979
make -C plugin dist VERSION=0.0.0-dev       # the plug-in for every platform Silo supports
```

| Path | What |
| --- | --- |
| `*.go` | The website's Go backend (standard library HTTP, SQLite). |
| `web/` | The React + TypeScript web UI (Vite): `src/site` the website, `src/plugin` the plug-in page, `src/shared` both. |
| `plugin/` | The Silo plug-in (Go, [Silo plugin SDK](https://github.com/Silo-Server/silo-plugin-sdk)). |
| `internal/badgekit` | What both share: Silo's badge values, rating badges, sizes, image rendering and the sync formats. |
| `internal/notices` | Writes `internal/badgekit/THIRD_PARTY_NOTICES.txt`, the licences of everything the binaries and pages include. |
| `docs/` | The guide, and [how the plug-in, Silo and the website talk](docs/connect.md). |

A tag `vX.Y.Z` publishes the Docker image and a GitHub release with the plug-in and its Silo
repository index. The release's page says what [CHANGELOG.md](CHANGELOG.md) says of that version,
so write its part there first.

## Documentation

- **Guide**: [docs/guide.md](docs/guide.md), step by step with screenshots.
- **What changed**: [CHANGELOG.md](CHANGELOG.md), every version since the first.
- **How the parts talk**: [docs/connect.md](docs/connect.md).
- **The plug-in**: [plugin/README.md](plugin/README.md).
- **Web UI**: `http://localhost:7979`, or `http://<your-server-ip>:7979`.
- **Username and password**: none. Sign in with your email; the first account is the admin.

## Contributing

BadgARR is a community project, and pull requests are welcome. `main` holds what is released;
new work goes to the `develop` branch, so please open pull requests against `develop`. Run the
same checks as the CI before you open one:

```bash
gofmt -l .
go vet ./...
go test -race ./...
cd web && npx tsc -b && npm run build
```

After adding, removing or upgrading a Go module or an npm package, write the licence notices
again (with `web/node_modules` installed); a test fails until they match:

```bash
go run ./internal/notices -w
```

## Bug Reports & Features

Found a bug or have an idea? [Open an issue](https://github.com/LukeSkywalker68/BadgARR/issues)
with:

- What you did, what you expected and what happened instead.
- Your BadgARR version (at the bottom of the website's menu), the plug-in's version and Silo's.
- Logs, if any: `docker logs badgarr`, and the plug-in's lines from Silo's log.

Remove keys, sync links, email addresses and server addresses from logs and screenshots before
you post them.

## Security

- **Secrets are stored as hashes.** Sessions, sign-in codes, BadgARR keys and pairing codes are
  random, and the database keeps only their SHA-256 hashes.
- **Cookies** are HttpOnly and SameSite, and Secure when BadgARR is reached over HTTPS.
- **Cross-site protection**: every change needs the site's own `X-Badgarr` request header, which a
  form or link on another site cannot send.
- **Sign-in limits**: codes expire after 10 minutes and allow 5 tries. Sign-in and pairing are
  rate-limited per IP address, and forwarded addresses are believed only from a trusted proxy.
  GitHub and Google sign-in check the state and use PKCE. Codes are emailed only over an
  encrypted connection.
- **Security headers**: a Content Security Policy that blocks framing, `X-Content-Type-Options`
  and `Referrer-Policy: no-referrer`. Uploaded and made images are served sandboxed.
- **Safe downloads**: the website and the plug-in refuse to fetch from private network
  addresses (unless you allow it), and check an image's size before decoding it.
- **Pack patterns are time-boxed**: each request gets one 10-second budget for all of a pack's
  patterns, and only a few run at once, so a hostile pack cannot keep the server busy.
- **Small image**: the Docker image is distroless, runs as a non-root user, and has no shell or
  package manager.
- **Signed plug-in builds**: every release lists SHA-256 checksums and a build-provenance
  attestation, which Silo shows as verified.
- **No analytics**, crash reporting or update checks.

The `badgarr-data` volume holds the accounts and profiles. Keys in it are hashed, but treat its
backups as private. Sign-in secrets (`GITHUB_`, `GOOGLE_`, `SMTP_`) live in your `.env` or stack
variables, not in the volume.

Please don't post security problems in a public issue. Open an issue that asks for a private
contact, without the details.

### Rating icons in Silo's web player

The Rating Icons page sets Silo's poster rating badges for every Silo app. Its other options (more
sources, Certified Fresh and the other badges, IMDb Top 250, sizes) are drawn by the
[Silo Rating Icons](https://github.com/jonatronnn/silo-rating-icons) userscript in Silo's web
player. Two ways to get them:

- **No installs (Silo on the same machine or network):** enter Silo's address under **Settings ›
  Connections** (or set `BADGARR_SILO_URL`). BadgARR then
  serves Silo's web player on port 7980: every request goes to Silo as it is (sign-in, live
  updates, video), and BadgARR adds two scripts to Silo's page, the admin's saved rating icons and
  the userscript, so anyone who opens Silo at that address sees the icons in any browser. Silo's
  own address keeps working as before. The browser keeps both scripts until a save or a new
  BadgARR changes them, and loads an age rating mark only when a title shows it, so a page load
  adds no wait.
- **In each browser:** install Tampermonkey, Silo Rating Icons and BadgARR's add-on from the
  Rating Icons page. Enter your Silo's address there too, so the add-on runs only on Silo and not
  on every website you open.

Silo's Android, Apple and Roku apps show the poster rating badges either way. They can also show
[badges and scores on their title pages](#badges-and-scores-in-silos-apps).

**Look:** the page's **Title pages in the web player** choice is either **Silo's row** (Silo's own
ratings row with the icons) or **Reception**, a block like MDBList's: each source's icon, its score
with its scale (74%, 67/100, 3.0/5, 1.5/4), the votes behind it, Metacritic's Must-See badge on
a title that earns it and its score in green, yellow or red, and a line of ranks: the IMDb Top 250,
IMDb's popularity chart and JustWatch's streaming charts with the places moved, and MDBList's most
voted (the last three need an MDBList key). Certified Fresh and Verified Hot also need enough reviews there. Clicking a score opens the
title on that review site in a new tab. Reception takes the place of Silo's row, which stays in the page hidden; **Overall icon
size** sets its size. On movie pages the poster's top then lines up with the top of the title logo,
as on MDBList (Silo lines up its bottom with the buttons', so a taller block moved it down). Series pages keep Silo's layout,
which has no poster.

### Badges and scores in Silo's apps

Off by default. Turn it on under **Rating Icons › Silo's apps** (an admin), and connect Silo's app
to the same address (the Silo proxy, port 7980) as its server. BadgARR then draws the badges into
the title's logo picture, which every Silo app shows, so nothing changes in the app or in Silo:

- **Phones and tablets** show up to three rows: the year (a series' first and last), the
  age rating's official mark, a series' episodes, 4K and HDR and the studio's or network's logo;
  then the IMDb, TMDB, Rotten Tomatoes and Metacritic scores; then Letterboxd, Trakt, Roger Ebert
  and the title's places on IMDb's popularity and JustWatch's streaming charts.
- **Macs, Apple TV, Android TV and Roku** show the first two rows.
- **A tall logo** leaves less room. A phone or tablet then shows the first two rows below it, a
  little closer together. On a Mac or TV the badges stand at its right, in up to four shorter rows
  (three on a Mac).
- **A title with several versions** shows every resolution it has, and HDR and audio only when all
  versions have the same: the apps don't say which one you pick.
- **A title without a logo** gets its name in BadgARR's own lettering, above the badges. That
  lettering has no Japanese, Korean, Cyrillic or other non-Latin letters: a title with one of
  those keeps Silo's own text.

You pick which badges show, with a preview. What the picture shows leaves the app's own text line,
so nothing shows twice. When drawing takes over 2 seconds or fails, the app gets Silo's own page
as always, and the badges are there at a later visit. The images for 4K, HDR and the studio are
the ones your profile gives Silo's poster badges. The scores need
[extra ratings](#extra-ratings) and the charts an MDBList key.

### Extra ratings

Connect MDBList under **Settings › Connections** and the BadgARR plug-in gives Silo **IMDb, Rotten Tomatoes (critics and
audience), Metacritic, Letterboxd, Trakt and Roger Ebert** scores, so no other ratings plug-in is
needed (Silo's own TMDB plug-in gives TMDB's). There is no key in Silo: the plug-in asks your
BadgARR, and the key stays in BadgARR. IMDb and Rotten Tomatoes go in Silo's own
fields, as Silo's MDBList plug-in sends them; Silo fills empty fields only, so scores another
provider already gave a title stay until it is refreshed.

1. Get a free API key on [MDBList](https://mdblist.com/preferences/) and save it under **Settings ›
   Connections › MDBList** (or set `MDBLIST_API_KEY`). Optional: a
   [Trakt app](https://trakt.tv/oauth/applications/new)'s Client ID under **Trakt** there (or
   `TRAKT_CLIENT_ID`) for Trakt's own scores.
2. Update the BadgARR plug-in in Silo: its new version adds the **BadgARR extra ratings**
   provider. Silo asks only the providers in a library's list: check **Admin › Libraries ›**
   a library's **Edit › Metadata › Provider Priority** lists **ratings**, ticked. Silo adds it when
   the plug-in is installed, or updated by hand; an automatic update may not, and then installing
   the plug-in again adds it.
3. In Silo, open **Admin › Settings › Library & Metadata**, tick Rotten Tomatoes (critics and
   audience), Metacritic, Letterboxd, Trakt and Roger Ebert under **Ratings** (IMDb always shows), then run **Bulk Metadata Enrichment** in Admin › Scheduled Tasks
   (or wait for its hourly run).
4. That task never asks again about a title it already has scores for, so a source added later
   (Trakt's own after you connect Trakt, or a source just ticked) reaches those titles only
   when Silo asks about them again.

**Check a title** on the Rating Icons page (admins) asks MDBList and Trakt about one title now and
shows each answer, what BadgARR had kept and what it gives Silo; the new answers replace the kept
ones. **Settings › Logs** notes each time Silo asks for scores, with how many titles got each one.

The Rating Icons page says whether it is on. MDBList's free key is for personal use, so only the
Silo servers of this BadgARR's **admins** get scores. Answers are kept for 7 days, and one request
covers up to 100 titles, well inside the free 1,000 requests a day. Use either this or the Extra
Ratings plug-in, not both. In the web player Roger Ebert shows a thumb up or down: a solid gold
thumb on a black badge with a gold ring, or MDBList's. Trakt's own scores are kept apart from
MDBList's, so a Trakt Client ID added later reaches titles already looked up without spending
MDBList requests; if Trakt refuses the Client ID, the Rating Icons page and the log say so. The
Trakt test under **Settings › Connections** shows the score Trakt gives a title it always rates.

## Privacy

BadgARR sends nothing to its developers. What it does contact:

- **nuviobadges.com**, for the list of packs.
- **The badge creators' own hosts** (GitHub and others), for a pack's files and images, when you
  open, preview or apply it. Your browser loads pack images from them too.
- **TMDB**, only if you connect it: the title and year of a sample or a file name you
  preview, to find its poster; and for Studio and Network badges, a studio's name or a title's
  TMDB ID, to find the company's logo.
- **GitHub or Google**, only when you sign in with them. BadgARR reads your account's email
  address.
- **Your SMTP server**, to send sign-in codes.
- **GitHub**, only if BadgARR has Silo's address: the Silo Rating Icons userscript, once per start.
  With badges in Silo's apps on, the rating icons too, and from **Metacritic** and **MDBList**
  the icons they host, each once per start. These requests name no title.
- **Your Silo**, only if BadgARR has its address: the proxy passes your Silo web traffic
  through and keeps none of it. With badges in Silo's apps on, it also asks Silo for the poster
  badge settings of the app's profile, with that app's own sign-in, and for the title's logo; the
  drawn logos and those settings stay in memory only, and the sign-in is not kept.
- **MDBList**, only if you connect it: the IMDb or TMDB IDs of titles your Silo asks
  scores for, its popularity, streaming and most voted charts for the Reception look, and there the IMDb ID of
  an opened title whose pages on Rotten Tomatoes, Metacritic or RogerEbert.com are not known yet (at most 100 a day).
  **Trakt**, only if you also connect it: the same IDs.
- **Wikidata**, only with the Reception look and BadgARR's Silo proxy: the IMDb ID of a title whose
  page is opened, once, for its page on Rotten Tomatoes, Metacritic and RogerEbert.com where MDBList names none.
- **Metacritic and MDBList**, from your browser: the Must-See and Must-Watch badges and MDBList's
  and JustWatch's icons (both from MDBList), where the Reception look or a preview shows them. The request does not say which page asked.
  The review sites learn of a title only when you click its score.

The Silo plug-in talks only to your Silo, your BadgARR and the hosts of the badge images your
profile uses; for extra ratings it sends your BadgARR the IMDb and TMDB IDs Silo asks about. For the live preview it sends your BadgARR up to 12 of your newest titles: name,
year, file name, badge values, ratings and a small poster. With them go your library's most common
age ratings, languages, studios and networks, with title counts and, for a studio or network, one
title's TMDB ID.

## Acknowledgments

BadgARR is built for [Silo](https://github.com/Silo-Server) and its plug-in SDK, and it lists the
packs that [nuviobadges.com](https://nuviobadges.com/) gathers. Thank you to the badge creators
whose packs it shows: Xperience, FR Badges, Badge Kit, Badger, Weebzone, Master System, Kingsize
and the community. Badge images belong to them; BadgARR loads them from the creators' own hosts
and does not re-host them.

- The badge maker's drawing code is ported from [FR Badges](https://github.com/farizmohd70/FR-Badges)
  by farizmohd70 (MIT; its notice is in `web/src/site/maker/draw.ts`).
- The pack templates in `web/src/site/maker/templates.ts` are ported from
  [Master System](https://github.com/jayedanik/nuvio-master-badge-system) by jayedanik (MIT, as
  its README states).
- Studio is based on the [Kingsize Fusion Badges](https://github.com/kingsizew/badges) template.
- Fonts: Inter, Poppins, Montserrat, Rubik, Space Grotesk, Oswald, Barlow Condensed, Bebas Neue,
  Anton, Playfair Display, Roboto Mono, Geist, Archivo, Noto Sans, Archivo Black, Orbitron,
  Press Start 2P and Rubik Mono One, under the SIL Open Font License 1.1, bundled from
  [Fontsource](https://fontsource.org). Inter also draws the text of the badges in Silo's apps.
- Icons: [Phosphor](https://phosphoricons.com/) (MIT). Flags:
  [flag-icons](https://github.com/lipis/flag-icons) (MIT). Rating logos:
  [Silo Rating Icons](https://github.com/jonatronnn/silo-rating-icons) and
  [Kometa](https://github.com/Kometa-Team/Kometa), downloaded when a profile uses them. Streaming,
  network and studio logos: FR Badges' "Logo Only" set and Kometa's
  [Default-Images](https://github.com/Kometa-Team/Default-Images) (which states no licence: BadgARR
  keeps only their names, in `web/src/site/maker/kometaNames.ts`, and loads each logo from GitHub
  when it is used). Metacritic's Must-See and Must-Watch badges and MDBList's icon load from their own sites, and JustWatch's icon from MDBList, unchanged.
  The logos are trademarks of their owners. The Silo icon on Connections is Silo's official project icon
  (© 2026 Silo Media L.L.C., a trademark of Silo Media L.L.C.), included unmodified as
  [Silo's brand guidelines](https://siloserver.org/brand#usage) allow for projects that work with
  Silo; it is not under BadgARR's MIT licence.
- Age rating marks: from [age-rating-kit](https://mrcanelas.github.io/age-rating-kit) by
  mrcanelas (MIT for its rating tables), which takes them from Wikimedia Commons. The marks are
  trademarks of their rating bodies, keep the licence of their Commons files and are not under
  BadgARR's MIT licence. The other 28 countries' marks (the Philippines, South Korea, India,
  Canada and more) come from Wikimedia Commons, as SVG or as Wikimedia's own PNG rendering. Most
  are public domain; those under CC BY-SA (Hong Kong, Greece, Vietnam, Korea's Restricted
  Screening) are credited with their authors on the Rating Icons page and in the notice, and keep
  their licence. Brazilian ratings: ClassInd / SNJ–DJCTQ. See
  `web/src/assets/agerating/NOTICE`.
- Pack badges and FR's streaming logos are not bundled: the one you pick is downloaded from its
  creator's site into your badge.

## Disclaimer

BadgARR is an independent, community-run project. It is not affiliated with, endorsed by or
supported by the Silo project, nuviobadges.com, Nuvio, the badge creators, or the \*arr projects
(Sonarr, Radarr and others). Please bring BadgARR questions here, not to them.

BadgARR is provided under the MIT License, with no warranty (see [License](#license)).

## AI Development Disclosure

BadgARR is developed and maintained with the help of AI tools.

## License

- [MIT](LICENSE)
- Copyright © 2026 LukeSkywalker68

Ported and bundled parts keep their own licences, listed under
[Acknowledgments](#acknowledgments). The licences of the software built into BadgARR (Go and
its modules, among them Silo's plug-in SDK under Apache-2.0, and the web pages' packages and
fonts), and of the Silo Rating Icons userscript the Silo proxy serves, are in full in
[THIRD_PARTY_NOTICES.txt](internal/badgekit/THIRD_PARTY_NOTICES.txt). Each release attaches it,
the Docker image has it in `/licenses/`, the website shows it at `/third-party-notices.txt` (the
**Licences** link at the foot of every page), and the plug-in on its page and with
`plugin-linux-amd64 licenses`.
