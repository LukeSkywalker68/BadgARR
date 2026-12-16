<p align="center"><img src="web/logo.svg" width="120" alt="Badgarr logo"></p>

# Badgarr

Poster badges for [Silo](https://github.com/Silo-Server), managed from one place. Badgarr is a
small website you run yourself: browse every Nuvio badge pack, test packs against real
release names, and (coming next) build your own badge setups that the
[Badgarr plug-in](https://github.com/LukeSkywalker68/silo-plugin-nuvio-badges) pulls into Silo.

## What it does today

- **Pack gallery** — every pack listed on [nuviobadges.com](https://nuviobadges.com/), as cards
  with a preview, creator, badge and group counts, collection filters, search and sorting.
- **Live test** — run a pack's badge rules against a 4K movie, a series episode, a 1080p Blu-ray
  or your own file name, and see exactly which badges light up.
- **Favorites** — star packs; kept per account on the server.
- **Sign-in** — GitHub, Google, or a 6-digit email code. The first account is the admin.
- **Profiles** — open a pack and press **Make a profile**. Badgarr maps each badge to the Silo
  poster-badge value it means (4K → resolution 2160p, Dolby Vision → hdr DV, …) with the same
  rules as the plug-in; change any value's badge in the profile editor. SVG badges are drawn to
  PNG in your browser when you save, because Silo takes PNG, JPEG and WebP only.
- **Silo servers** — add a server, pick its profile and copy its secret **sync link** (shown once;
  make a new one any time, which retires the old one). Turn on **Lock badges in Silo** to make
  Badgarr the only place badges change.

Coming next: **Badge Studio** (mix looks from any pack, recolour text badges).

## Connect Silo

1. In Badgarr: **Profiles** — make one from a pack. **Silo servers** — add your server, pick
   the profile, copy the sync link.
2. In Silo: install the Badgarr plug-in (0.9.0 or later), then Admin › Plugins › Badgarr ›
   settings › **Badgarr sync link**: paste the link and save.
3. The plug-in syncs within a minute, then checks every 10 minutes. When the profile changed it
   uploads the badge images and saves Silo's Poster badges; Badgarr's Silo servers page shows the
   result it reports back.

Silo calls Badgarr, never the other way round, so Badgarr needs no access to Silo. The link is
the only credential: keep it secret, and put Badgarr behind HTTPS before it is on the internet.

Badge images belong to their creators. Badgarr links to them on the creators' own hosts and
does not re-host them.

## Run it with Docker

On the machine that runs Silo (or any Linux box with Docker):

```bash
mkdir badgarr && cd badgarr
curl -fsSLO https://raw.githubusercontent.com/LukeSkywalker68/BadgARR/main/compose.yaml
curl -fsSL -o .env https://raw.githubusercontent.com/LukeSkywalker68/BadgARR/main/.env.example
nano .env            # set BADGARR_BASE_URL to the address you will open, e.g. http://192.168.1.10:7979
docker compose up -d
```

Open the address, choose **Sign in**, enter your email, and read the code from the log
(until you set up email):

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

Data (accounts, favorites) lives in the `badgarr-data` Docker volume.

## Settings (.env)

| Variable | Meaning |
| --- | --- |
| `BADGARR_BASE_URL` | Address people open (required for sign-in callbacks). |
| `BADGARR_SIGNUPS` | `closed` (default) or `open`. |
| `BADGARR_ALLOWED_EMAILS` | Comma-separated addresses that may sign up while closed. |
| `GITHUB_CLIENT_ID` / `GITHUB_CLIENT_SECRET` | [GitHub OAuth app](https://github.com/settings/developers); callback `<BASE_URL>/auth/github/callback`. |
| `GOOGLE_CLIENT_ID` / `GOOGLE_CLIENT_SECRET` | [Google OAuth client](https://console.cloud.google.com/apis/credentials) (Web application); redirect URI `<BASE_URL>/auth/google/callback`. |
| `SMTP_HOST`, `SMTP_PORT`, `SMTP_USER`, `SMTP_PASSWORD`, `SMTP_FROM` | Email for sign-in codes (port 587 STARTTLS or 465 TLS). |
| `BADGARR_TRUST_PROXY` | `1` behind a reverse proxy or Cloudflare Tunnel. |
| `BADGARR_ALLOW_PRIVATE_FETCH` | `1` to allow packs hosted on your private network (off by default). |

## Putting it on the internet later

Badgarr is built to be public: sessions are HttpOnly cookies, every change needs the site's
own request header, sign-in codes are rate-limited and expire, and the server refuses to
download packs from private network addresses. A simple way to publish it is a
[Cloudflare Tunnel](https://developers.cloudflare.com/cloudflare-one/connections/connect-networks/)
to `http://badgarr:7979`, with `BADGARR_BASE_URL=https://your.domain` and
`BADGARR_TRUST_PROXY=1`.

## Development

```bash
go test ./...
BADGARR_DATA=./data go run .
```

MIT licensed.
