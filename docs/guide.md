# BadgARR guide

From nothing to badges on your Silo posters, step by step. It takes about ten minutes.

You need:

- A **Silo** server, and an administrator account on it.
- A machine with **Docker** to run BadgARR: the Silo machine itself is fine.

> [!WARNING]
> BadgARR is beta software. Before you apply your first profile, note your badge settings in
> Silo (**Admin › Server › Appearance › Poster badges**), so you can put them back.

<p align="center"><img src="images/silo-posters.jpg" width="100%" alt="Silo's home page: posters with badges from BadgARR"></p>

**Contents**

1. [Run BadgARR](#1-run-badgarr)
2. [Sign in](#2-sign-in)
3. [Pick a badge pack](#3-pick-a-badge-pack)
4. [Make a profile](#4-make-a-profile)
5. [Fill in the badges a pack lacks](#5-fill-in-the-badges-a-pack-lacks)
6. [Install the plug-in in Silo](#6-install-the-plug-in-in-silo)
   - [Rating Icons](#rating-icons): rating logos, the Reception look and extra ratings
   - [Behind Nginx Proxy Manager](#behind-nginx-proxy-manager): an https address with the badges in it
7. [See it in Silo](#7-see-it-in-silo)
8. [Studio: a set of your own](#8-studio-a-set-of-your-own)
9. [If something is wrong](#if-something-is-wrong)

## 1. Run BadgARR

BadgARR is one container. Make a folder with the compose file and a settings file:

```bash
mkdir badgarr && cd badgarr
curl -fsSLO https://raw.githubusercontent.com/LukeSkywalker68/BadgARR/main/compose.yaml
curl -fsSL -o .env https://raw.githubusercontent.com/LukeSkywalker68/BadgARR/main/.env.example
```

Nothing in `.env` has to change: BadgARR uses the address you open it at, so there is no IP
address or port to type in. Start it:

```bash
docker compose up -d
```

<details>
<summary>The compose file, if you'd rather paste it</summary>

Save this as `compose.yaml` next to your `.env`:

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

</details>

**Without Compose**, one command does the same:

```bash
docker run -d --name badgarr -p 7979:7979 \
  -v badgarr-data:/data --restart unless-stopped \
  ghcr.io/lukeskywalker68/badgarr:latest
```

**With Dockhand or Portainer**, create a stack from Git instead: repository
`https://github.com/LukeSkywalker68/BadgARR`, branch `main`, compose file `compose.yaml`. No
environment variables are needed.

## 2. Sign in

Open BadgARR, such as `http://192.168.1.10:7979`, and choose **Sign in**. Enter your email address. Until you set up email
(**Settings › Connections › Email**), the 6-digit code is written to the log:

```bash
docker logs badgarr
```

The first account is the admin. After that, only people you invite can sign up; see
[Invite people](#invite-people). GitHub, Google and single sign-on with your own provider (Authentik,
Authelia, Pocket ID, Keycloak…) can be turned on too, under **Settings › Connections**.
Once you have a password (Settings › Security), choose **Password** on the sign-in page to sign in
with your email or username and it.

**Settings** in the side bar shows your account (email, role, the date you joined, your favorite
packs), your connections, the logs and everything else you set up once.

![The Settings page](images/settings.png)

**Settings** has these sections: **Account**, **Security**, **Connections**, **Alerts**, **Logs** and, for
admins, **Invitations** and **Backups**. **Account** starts with a **Setup** checklist (pick a pack, make
a profile, connect a Silo server, first sync) and notes a Silo server whose plug-in is older than
BadgARR; set your **Name** and a **Username** there (unique; you can sign in with it instead of
your email, and the code still goes to your email), and choose the **Design** ([Classic or
New](#classic-or-new)) and the **Theme**: Light, Dark, or your device's. **Security** has your **Password** (optional; at least 10 characters; saving it
signs out your other browsers; changing it later asks for the current one, unless you signed in
in the last 15 minutes, so a forgotten one is replaced after an email-code sign-in), **Two-step
sign-in** (scan the QR code with an authenticator app, enter its code, and save the ten recovery
codes; each works once in place of the app's code), and the browsers signed in to your account:
sign one out, or **Sign out everywhere else**. **Alerts** sends your Silo servers'
troubles to ntfy, Pushover, Discord, a webhook (JSON) or Healthchecks, each with **Test**: a
server that stops checking in (5 to 60 minutes after its next check was due; a paused one never counts), a sync that fails
or that the removal guard holds back, a server that is back, a plug-in update. Each trouble alerts
once. **Backups** (admins) copies BadgARR's database into `backups` in its data folder each night
after 03:00 and keeps the newest 3, 7, 14 or 30; **Make a backup now** adds one you keep until you
delete it. **Download** one, or **Restore** it (or **Restore from a file…**): accounts, profiles,
servers and settings become the backup's, after a safety copy of everything as it was. Browsers
stay signed in only for accounts the backup has under the same address.

**Connections** shows each Silo server as a tile with its state. Click one for its settings:
**Connection** (name, a new key, pairing again), **Profile**, **Syncing** and **Activity** (its
last sync and its plug-in's newest log lines); **Save changes** keeps them. **Add a Silo server**
connects another, with a key or by pairing. A server's **Syncing** settings (plug-in 0.9.23 or
later): **Syncing** On or **Paused** (Silo keeps its badges as they are), **Check BadgARR every**
1, 5, 15 or 60 minutes, and the **Removal guard**, which holds back a sync that would remove more
than half of the badge images Silo shows (from 10 up) until you press **Apply anyway**.

Below the servers, an admin sets up what BadgARR works with. Click a tile, fill it in and press
**Save**: BadgARR tests it first and uses it at once, so nothing has to go in Docker's `.env`.

- **Ratings**: the keys of **MDBList** and **Trakt** (extra ratings) and **TMDB** (studio and network
  logos, and posters), each with a link to the page that gives you one.
- **Addresses**: **BadgARR's address**, the one people open (**Use** fills in the one you are on). It
  goes in sync links, sign-in callbacks and the plug-in's page in Silo, which otherwise has no name
  to show: it never shows an IP address. **Silo's address** turns on Silo's web player through
  BadgARR, with the rating icons.
- **Email**: the mail server that sends sign-in codes and invitations. **Use Gmail** fills in Google's; it needs an
  [app password](https://myaccount.google.com/apppasswords), not your Google password.
- **Sign-in**: **Google**, **GitHub** and **OpenID Connect**. Each shows the redirect address to copy
  into the other side.

A value that is set in Docker works until you save one here, which is then used instead; **Remove**
goes back to Docker's. Keys and passwords are kept in BadgARR's database (and so in its backups) and
never shown again. If a wrong address keeps you out, run
`docker exec badgarr badgarr settings-reset address` and restart BadgARR.

![Settings › Connections: Silo servers, ratings, addresses, email and sign-in](images/connections.png)

### Classic or New

BadgARR has two designs. **Classic** is the default, and the one in this guide's pictures. For the
other one, choose **New** under **Settings › Account › Appearance › Design**. It changes at once, only
in the browser you are using, and you can go back the same way. Both designs do the same things and
have a light and a dark theme.

What is different in **New**:

- The menu is along the top, with **Settings** behind the cog; on a phone it is at the bottom.
- **Packs** opens with one popular pack after another on a stack of your own posters, which you can
  swipe as in Classic, then a row for each collection. Search, or press **Show all**, to see the
  packs in one list with filters. Until Silo is connected, you see drawn sample films.
- A profile and **Rating Icons** show one part at a time, with the preview beside it. On a phone,
  **Save** stays at the bottom of the screen.

![The Packs page in the New design](images/design-start.jpg)

![A profile in the New design](images/design-profile.png)

### Invite people

An admin invites people under **Settings › Invitations**. Set up email first (**Settings › Connections ›
Email**): new people confirm their address with a code, which otherwise only reaches BadgARR's log.

- **Invite someone** makes a link for one person. It works once, for 7 days. Choose **Create link** to
  send it yourself, for example in a chat, or **Send email** to let BadgARR send it; that invitation
  works for that address only. Choose the **Role** (an **Admin** can change everything on this BadgARR,
  a **Member** only their own things) and add a note if you like. The link is shown once; if it gets
  lost, **Cancel** the invitation and make a new one.
- **Create invite code** makes one code for several people, with a label and the most accounts it may
  make. **Copy code** gives you the code, **Copy link** a link with the code in it. **Turn off** stops a
  code until you turn it on again.

The person opens the link, or chooses **Sign up** on the sign-in page and enters the code, and fills in
a username, their email address and a password (at least 10 characters). BadgARR emails them a 6-digit
code; the account is made once they enter it. Each person has their own favorites, profiles and Silo
servers. Deleting an invitation keeps the accounts made with it.

![Settings › Invitations: invited people and invite codes](images/invitations.png)

Two settings in Docker let people in without an invitation: `BADGARR_ALLOWED_EMAILS` lists addresses
that may sign in with an email code, which makes their account, and `BADGARR_SIGNUPS=open` lets anyone
sign up.

## 3. Pick a badge pack

The **Packs** page opens with a search box and the number of packs, badges and creators. The
**From your Silo** card is a stack of your newest movies and shows (or samples, until Silo is
connected), with one popular pack after another on their posters, your profile's badge look and each
title's scores. The stack rolls on by itself. You can also swipe it, or drag it with the mouse: left
for the next poster, right for the one before. The thin lines under the title go to a poster, the
bars under the card pick a pack, and the button beside them stops the posters. Below it, **Quick
start** sums up the steps, and a wall of posters shows badges the way Silo draws them.

![The Packs page](images/home.png)

Further down, **All packs** lists every pack [nuviobadges.com](https://nuviobadges.com/) indexes,
from Xperience, FR Badges, Badge Kit, Badger, the community, Weebzone and Master System. Filter by
source or type, search, or sort by popularity.

![All packs](images/packs.png)

**Preview & edit** opens a pack with a **live preview**: the pack's own rules run on a release
name, so you see exactly which badges a poster gets. Once Silo is connected, the preview uses your
own newest Silo titles; until then it uses samples, or any file name you type.

![A pack's live preview on a typed file name](images/pack.png)

From here:

- **Apply** sends the pack to your Silo servers straight away.
- **Customize first** makes a profile from it and opens the profile editor, so you can change
  things before Silo sees them.

## 4. Make a profile

A profile is everything a Silo server shows: the badge image for each Silo badge value, the badge
size and the rating badges. BadgARR maps each of the pack's badges to the Silo value it means
(4K → 2160p, Dolby Vision → DV, and so on).

![A profile and its poster preview](images/profile.png)

In the profile editor you can:

- **Look on posters**: preview a poster with this profile, and set Silo's **badge size** from
  XX small to XX large.
- **Badge look**: with **Same size for every badge** on, BadgARR redraws every badge at one size.
  Logos without a plate of their own get one.
- **Rating badges** are set once for all your Silo servers on the **Rating Icons** page (below),
  not in each profile.
- **Pick each value's badge**: every Silo value (2160p, DV, Atmos, …) has its own row. Choose a
  badge, or **Silo's own text badge**. **Show every Silo value** lists the ones the pack has no
  badge for, too. **Place** puts the whole group in a corner or on an edge; Silo follows the place shown,
  the default included, even for a badge it had somewhere else before. **Badge order** (under
  the poster) sets which badge is on top, in the middle and at the bottom where badges share a
  corner or an edge, rating badges included; the poster follows it. Silo shows at most 3 in a
  corner and 4 on an edge, counting the ones a title has a value for, so the first ones win
  (plug-in 0.9.22 or later). **Silo's order** goes back to Silo's own. **In Silo** turns the
  badge on or off in Silo; left as it is, a badge with images is turned on (with **Turn on badges
  that get an image**) and one without is left as Silo has it. **Other Silo badges** has the same
  switch for Silo's badges that take no images: Year, Runtime, Request status, Availability,
  Subtitles, Multi-audio, Advisory age and the combined Resolution + HDR badges (plug-in 0.9.20 or
  later).
- **Age rating, Language, Studio, Network and Show status**: Silo's badges beyond the file's
  details. Age rating, Language, Studio and Network list the values your own library has, with
  how many titles have each, most first: the BadgARR plug-in (0.9.15 or later) reads them from
  Silo with its poster samples. A pack's streaming-service badges (Netflix, Max / HBO Max, …) go on
  the networks and studios of the same name: **Use the pack's N** fills a section with them, and a
  pack's logo-only versions are offered on each row. **Use Kometa's N** gives the Studio and
  Network values that have no image yet the logo badges of Kometa's
  [Default-Images](https://github.com/Kometa-Team/Default-Images) (32 streaming services, about 280
  networks and 480 studios, loaded from GitHub). **Switch to Kometa's N** replaces the badges those
  values already have (made, or the pack's) with Kometa's logos, after asking; each row's menu also
  offers its value's Kometa logo, to switch one at a time. **Kometa logos only** does it all at
  once, after asking: every value Kometa has a logo for gets it, the other badges (made, or the
  pack's) are removed, and **Hide values without an image** is turned on, so posters show a studio or
  network only when it has Kometa's logo. Values with an image that your library no
  longer lists (its most common values change as it grows) stay in the list, marked **no longer
  listed**, and count too. Silo keeps up to 32 images a badge; the other
  values keep Silo's text badge. **Hide values without an image** shows nothing for them instead:
  BadgARR gives your library's other common values an invisible image (plug-in 0.9.16 or later;
  rarer values still get the text). Older plug-ins sync the other badges as before and leave these
  out.

![The badges of the HDR / Dolby Vision values](images/values.png)

![Studio and Network: the studios have Kometa's logos, and the networks take the FR Neon pack's streaming badges](images/networks.png)

**Badge coverage** lists, for the age rating, language, studio and network, how many of the values
your Silo library has get an image, and how many titles that covers; **Go to** opens the badge's
section. A save sends only the images that changed, so saving a big profile stays quick.

**Sync now** saves the profile, shows what it changes on each server compared with what that
server applied last (badge images added, removed and changed, places, order, switches, size and
rating badges, and whether the removal guard would hold it back), and sends it to your Silo
servers. On **Profiles**, **Export**
downloads a profile as a file, **Import a profile…** makes a new one from such a file (on this or
another BadgARR), and **Duplicate** copies one.

### Go back to an earlier version

The **History** tab of a profile lists its versions: each save that changes something keeps the one
before it, up to the newest 30 (fewer when a profile's own images are very big). Pick one to see
what going back to it changes, on a poster and badge by badge.

![A profile's history: its saved versions, and what going back to one changes](images/history.png)

- **Go back to this version** makes the profile what it was then, its name and settings too. It is a
  save like any other: Silo servers using the profile show it within a minute, and the version you
  leave joins the list, so you can undo it. If a server's removal guard holds it back, press
  **Apply anyway** at the top of the page.
- **Keep it as a copy** makes a new profile from that version and leaves this one as it is.

The history starts with the first save after updating to a BadgARR that has it. It is part of
BadgARR's backups, and deleting a profile deletes its history.

## 5. Fill in the badges a pack lacks

Most packs miss some of Silo's values: combined ones like **DV HDR10+** or **DV HLG**, for
example. A section with missing badges has a **Make the N missing** button. It makes all of them
in one go, in the pack's own style:

- **Joined**: a combined value becomes the pack's own badges side by side (Dolby Vision + HLG).
  This works with every pack.
- **The creator's template**: for packs whose creator publishes how they draw their badges,
  BadgARR draws your words the same way. Master System's Audiophile VFD and Pristine are built in.
- **A look**: one of the maker's 26 looks, with the words you type.

For **Language** each badge gets the language's flag and code (🇯🇵 JA). For **Studio** and
**Network** BadgARR takes each company's logo from Kometa's Default-Images, else from TMDB (that
needs a TMDB key), and draws it in one colour on the pack's plate; a company without a logo gets
its name. **Edit** can give a logo its
own colours back (Picture tab, tint off).

**Colours** sets the batch's plate, text (and one-colour logo) and border colours in place of the
look's: tick the ones to change and pick each colour. A gradient plate keeps its shading. Creator
templates and the pack's joined badges draw their own colours, so they stay as they are.

A section with badges made in the profile also has a **Recolour N made** button. It draws them
again, as they were made, in the colours you pick (and with any words you change); save the
profile to send them to Silo.

![Make the missing badges: languages with their flags](images/missing.png)

Each badge can be changed afterwards. Press **Edit** on its row to open the **badge maker**. Its
**Pack style** tab has the same three choices for that one badge:

![The badge maker's Pack style tab](images/maker-pack-style.png)

The **Picture** tab puts a picture on the badge: a badge from any pack, a streaming logo, one of
1,500 icons, a flag, or your own image. A picture can be resized, rounded, turned one colour or
made brighter. The **Looks**, **Text**, **Colours** and **Shape** tabs work like the
[FR Badges maker](https://farizmohd70.github.io/FR-Badges/make.html).

![The badge maker's Picture tab](images/maker-picture.png)

Badges you make are kept inside the profile, so they need no hosting. **Save** the profile to send
them to Silo.

## 6. Install the plug-in in Silo

1. In Silo, go to **Admin › Plugins › Repositories › Add repository** and add:

   ```
   https://raw.githubusercontent.com/LukeSkywalker68/BadgARR/main/repository.json
   ```

2. Install **BadgARR** from the plug-in catalog.

**The easiest way: sign in to Silo from BadgARR.** In BadgARR, open **Settings › Connections**, press **Add a Silo
server** and pick **Sign in to Silo**, like Silo's own apps:

- Enter your Silo's address (its `https://` address; plain `http://` only for an address on your
  own network, such as `http://silo:8080`), a name and the profile.
- **Sign in with a code**: press **Get a code**. BadgARR shows an eight-digit code and a QR code.
  Scan it with your phone, or open Silo's activate page on any device where you are signed in to
  Silo as an administrator, enter the code and press **Continue**.
- **Password**: or enter your Silo administrator's username and password.

BadgARR then sets the plug-in up for you: it makes the server's **BadgARR key** and a **Silo API
key** for the plug-in, saves both in the plug-in's **Set up once** settings, and signs out of Silo.
It keeps neither your password nor Silo's sign-in. The plug-in syncs within a minute. A Silo account
whose main profile has a PIN can't be used this way: use the keys below instead.

**Or by hand, with keys:**

3. In BadgARR, open **Settings › Connections**, press **Add a Silo server** and pick **With a key**: give the server a name,
   pick its profile and press **Make a key**. Copy the **BadgARR key**.

   ![Add a Silo server with a key](images/servers.png)

4. In Silo, make an **API key** for an administrator account.
5. In Silo, open **Admin › Plugins › BadgARR**. Under **Set up once**, paste the **BadgARR key**
   and the **Silo API key**, and save.

That's it. The plug-in connects by itself, applies the profile within seconds, then checks for
changes every minute. Its page in Silo's admin menu (**BadgARR**, under Plugin apps) shows both
connections and the last sync:

![The BadgARR plug-in page in Silo](images/silo-plugin.jpg)

Further down, it previews one of your own titles with its badges: the poster in Silo, the title's page
in Silo's web player with the look you chose under **Rating Icons**, and the same page in Silo's apps on
a phone and a TV, drawn by BadgARR just as for the apps. Pick one to see it larger; **Shuffle** picks
another title.

Silo draws the plate behind a poster's scores itself, in the poster badge style chosen in Silo. BadgARR
leaves that style as it is and shows it in its previews, here and on the website; the website learns
a changed style within 12 hours, or at once with **Sync now**.

![A title's poster and web player previews](images/silo-plugin-badges.jpg)

**No keys?** Leave **Set up once** empty. On the plug-in's page press **Connect to Silo** and
approve the code (Silo's own device sign-in), then **Pair with BadgARR**: enter your BadgARR address
and approve the code on the website.

## Rating Icons

**Rating Icons** in the side bar sets the rating icons for all your Silo servers at once, with the
options of [Silo Rating Icons](https://github.com/jonatronnn/silo-rating-icons). The preview at the
top shows your choices on a made-up title: its page in Silo's web player, and a poster beside it with
your own profile's badges. **Low scores** shows a title that was not liked, with the other icons.

![The Rating Icons page](images/ratings.png)

- For each rating (IMDb, TMDB, Rotten Tomatoes critics and audience, Metacritic, Letterboxd,
  Trakt and TheTVDB): **Official** logo, **Alternative** icon (the ones mdblist.com uses),
  **Text** or **Hidden**, and its own size. **Overall icon size** scales them all. For Roger Ebert,
  BadgARR draws a thumb up (3 stars of 4 and more) or down: a solid gold thumb on a black
  badge with a gold ring (**Official**) or MDBList's (**Alternative**).
- **Title pages in the web player**: **Silo's row**, or **Reception**, a block like MDBList's with
  each score, its scale (74%, 67/100, 3.0/5) and the votes behind it. **Overall icon size** sets
  its size too. All ratings stay on one row where there is room: a long row gets smaller gaps, then
  slightly smaller ratings; on a phone it wraps. With Reception, a movie's poster lines up with the
  top of its title logo, as on MDBList. A series' page keeps the series' ratings when you pick a
  season; an episode shows its own.
- **Title page badges** (**Show** or **Hide**): on a title page in the web player:
  - Right above the ratings, the images your profile gives the title's values in Silo's poster
    badges (4K DV, Atmos, 5.1, its codec, container, studio or network, a show's status), the
    same ones its poster uses. Only badges turned on with an image for the value show, and a
    combined badge (Resolution + HDR) stands for its parts, as on posters. The invisible images
    that **Hide values without an image** gives values on posters leave no gap here.
  - On Silo's chip line, the year (an episode's air date on its page) and runtime become badges
    with a calendar and a clock, a
    series' season and episode counts ("1 Season", "12 Episodes") badges with layers and a play
    button (from Silo's English text; in another language Silo's chips stay). The age a service
    suggests ("Common Sense 11+") becomes a badge with a grown-up and a child and just the age, 11+;
    point at it to see who suggests it. Silo shows that one only to profiles that turned on
    **Show advisory age** under Silo's Settings › Title Pages, and only on titles it has an age for.
    The age rating becomes its rating board's official mark. Every country's marks are used, since a
    library mixes countries: 40 countries, from
    [age-rating-kit](https://mrcanelas.github.io/age-rating-kit) (the United States' MPA and TV
    Parental Guidelines, Brazil, the United Kingdom, Germany, Australia, the Netherlands, Japan, New
    Zealand, Mexico, Taiwan, Poland and Spain) and from Wikimedia Commons: the Philippines (MTRCB),
    South Korea (KMRB: ALL, 12, 15, 19, the 18 used before May 2024 and Restricted Screening),
    India (CBFC: U, UA, A), Canada (films, TV and Québec), Ireland, Argentina, Denmark, Finland,
    Hungary, Italy, Nigeria, Norway, Russia, Saudi Arabia, Singapore, Slovakia, Slovenia (TV),
    South Africa, Thailand, Turkey (films and TV), the United Arab Emirates, Indonesia, Hong Kong,
    Greece (TV), Vietnam (the 2017 film ratings), Kenya, France (TV) and Portugal (TV). Where the
    Commons drawing is too heavy to carry, the mark is a small picture of it instead. PG-13,
    TV-MA, R-13, NC16 or Livre each find their own mark, and "FSK 16", "BR-14" or "Rated R" too.
    "19" (or "19+") uses a country's own 19 where it has one (South Korea's, on a Korean title) and
    MTRCB's R-18 on a Filipino or Tagalog title (the MTRCB has no 19). On any other title it shows
    as the adult rating of the title's own country: NC-17 in the US, R18+ in Japan, R 18+ in
    Australia, 18 in the UK or Germany, A in India, III in Hong Kong (each board's is marked
    `"adult": true` in boards.json); a country without one, such as Denmark, gets the first
    country's. NR (Not Rated, Unrated) shows BadgARR's own NOT RATED mark. India's
    UA 7+, UA 13+ and UA 16+ (from November 2024) have no mark yet, so Silo's chip stays for them.
    A rating several countries share (16, PG) goes to the title's production country, then its
    original language, then the country picked under **Age ratings: first** (the United States
    unless you change it). **All marks** opens the list of every country's marks, with the
    credits the licences ask for. A rating with no mark uses the image your profile gives
    Silo's **Age rating** poster badge for it when that badge is on; otherwise Silo's own chip
    stays. Rating Icons is the one place that sets the title page's age rating; the profile's Age
    rating badge is for posters.
  - Silo's resolution, HDR and audio chips (2160P, DD+ ATMOS) step aside while the row above the
    ratings shows them. A value with no badge image keeps Silo's chip.
  - The row follows the **Edition** or **Version** you pick on the page: a 1080p IMAX edition shows
    its own resolution, HDR, audio, container and release badges, not the 4K file's. The release
    (BluRay, WEB-DL) comes from the file's name, which Silo gives only to people who may see file
    paths. Posters show Silo's pick, the best file.
  - **Year, rating, time** and **Badge row** set the heights of the two lines, each from 0.8x to
    2x; 1.00x is as tall as Silo's chips. The preview's first title shows both with the badges of
    the profile on your Silo server.
  - **Title pages only**: pick **Studio**, **Network** or both to turn them off on Silo's posters
    and show them only in the badge row above the ratings. Silo then never draws its text badge
    for a studio or network without an image, and the row shows the logo your profile gives the
    title's value, or nothing. The sync turns the badge off on posters (the profile page shows
    **In Silo: Title pages only**), and no invisible images are needed, so all 32 of Silo's
    places can hold logos. Silo's TV and phone apps show neither badge then. With **Title page
    badges** on **Hide**, this changes nothing.
- **Badges**: Certified Fresh, Verified Hot and Metacritic Must-See from a score you choose, and
  the IMDb Top 250 rank. With Reception, Metacritic's own Must-See badge (Must-Watch on a series)
  takes the place of its icon, Certified Fresh and Verified Hot are twice as tall as the plain tomato
  and popcorn so their words can be read, and the ranks sit on a line of their own, as big as the
  IMDb rating above them.
- **Review minimums**, with Reception: Certified Fresh also needs 80 reviews for a film or 20 for a
  series, and Verified Hot needs 500 ratings and is for films only, as on Rotten Tomatoes. A title
  with fewer, or whose score came without a count, keeps the plain tomato or popcorn. BadgARR can't
  see Top Critics, verified ratings or a limited release (where Rotten Tomatoes asks for fewer
  reviews), so the badges come close to its rules but are not the same.
- **Metascore colors**, with Reception: Metacritic's score sits in its own green (61 and up), yellow
  (40 to 60) or red box.
- **Ranks**, with Reception: a title's place on IMDb's popularity chart ("#13 Popular ▼4", with the
  places it moved), on JustWatch's streaming charts ("#28 Streaming ▼2") and among the titles
  getting the most votes on MDBList ("#6 Most voted"), each for the top 100 movies and the top 100
  series. All three come from MDBList, so they need its key (**Settings › Connections**) and Silo
  opened through BadgARR's Silo proxy. BadgARR asks for the charts twice a day (12 of MDBList's
  1,000 free requests).
- **Links**: with Reception, clicking a score opens the title on that review site in a new tab.
  Through BadgARR's Silo proxy, Rotten Tomatoes and Metacritic open the title's own page too, and
  Roger Ebert opens the review itself, as MDBList (if connected) or Wikidata names them.
  Without a page, and for JustWatch, the link opens the site's search.

![A movie in Silo with its badges and the Reception look](images/silo-movie.jpg)

![A series in Silo with Metacritic's Must-Watch badge, the ranks, and badges on every episode](images/silo-series.jpg)

- **Silo's posters**: with **Set Silo's poster rating badges** on, IMDb, TMDB and Rotten Tomatoes
  show their icon on Silo's posters in every Silo app, each in the place you pick. Silo draws
  them at the badge size your profile sets.
- **Silo's web player**: with Silo's address under **Settings › Connections** (Silo on the same
  machine or network), open
  Silo at the address the page shows: BadgARR passes everything to Silo and adds the icons, with
  nothing to install ([Behind Nginx Proxy Manager](#behind-nginx-proxy-manager) gives it an
  https address). Otherwise install the Silo Rating Icons userscript, then **Install BadgARR's
  add-on**, which loads these settings into the userscript and picks up each change you save.
  Enter **Silo's address for the add-on** (such as `https://silo.example.com`) and save: the
  add-on then runs only there. Without it, it runs on every website and starts only where a page
  turns out to be Silo. The add-on loads the age rating marks from BadgARR's own address, so
  BadgARR must be reachable from that browser.
- **Movie poster**: **Silo's size**, or **Large** for a poster up to 320 pixels wide on the web
  player's movie pages, about one and a half times Silo's own. It needs a browser window at least
  1024 pixels wide; series pages have no poster.
- **Christmas and New Year** (off by default): a string of lights, falling snow, a red and green
  glow and red buttons on every page of Silo's web player, with snow and a Santa hat on a title's
  Play button. On New Year's Eve and in January there is a golden garland, a golden glow and golden
  buttons instead; the first visit starts with a welcome screen, where a clock strikes twelve over a
  city and fireworks go up. It closes by itself after nine seconds and comes once a year in each browser. Turn
  on **Lights, snow and fireworks in Silo's web player**, pick the first and last day (1 December to
  6 January to start with) and save; reload Silo to see it. It
  comes back each year between those days. It goes away while a video plays, and stands still for
  people who ask their device for less motion. Everyone who opens Silo through BadgARR's Silo address
  sees what an admin saved; the add-on shows your own choice. Silo's phone, Mac and TV apps draw their
  own pages, so they don't show it.
- **Silo's apps** (off by default): badges and scores on title pages in Silo's own iPhone, iPad,
  Mac, Android, Apple TV, Android TV and Roku apps. BadgARR draws them below the title's logo and
  hands the app that picture; nothing in Silo changes.
  1. An admin turns on **Show badges and scores on title pages in Silo's apps**, picks the badges
     and saves. The preview shows a made-up movie and series on a phone, a Mac and a TV, with your own
     profile's badges.

     ![A made-up film in Silo's apps on a TV, a Mac and a phone](images/ratings-apps.jpg)
  2. In Silo's app, connect to the address the page shows (BadgARR's Silo proxy) as the server. On
     Silo's own address the app looks as before. For an https address, or to keep the one your
     apps already use, see [Behind Nginx Proxy Manager](#behind-nginx-proxy-manager).

  <img src="images/silo-app.jpg" width="320" alt="A movie in Silo's iPhone app: its badges and scores below the title's logo">

  A phone shows three rows, a Mac and a TV two. Below a tall logo, a phone or tablet shows only
  the first two (the facts and the first five scores), so the logo stays readable. A Mac and a TV
  put the badges at a tall logo's side instead, in up to four shorter rows (three on a Mac). The apps
  don't tell BadgARR which version you pick on the page, so a title with several shows what is
  right for all of them: every resolution (4K and 1080p), and HDR, audio and the like only when
  all versions have the same. When one of the resolutions has no badge image, none is shown. The
  badges are drawn the first time a title is opened: if that takes over 2 seconds, the app gets
  Silo's own page and the badges are there the next time. A title without a logo picture gets its
  name in BadgARR's own lettering, above the badges. That lettering has no Japanese, Korean,
  Cyrillic or other non-Latin letters: a title with one of those keeps Silo's text, and so does an
  app with title logos turned off. The year, age rating and scores on the picture are left out of
  the app's own line. For that reason the app's **Edit metadata** screen opens with an empty year
  and age rating there; saving it changes only what you type, so nothing is lost.
- **Extra ratings**: IMDb, Rotten Tomatoes, Metacritic, Letterboxd, Trakt and Roger Ebert scores. When BadgARR's admin
  connects MDBList under **Settings › Connections** (with a free key from
  [MDBList](https://mdblist.com/preferences/)), the
  BadgARR plug-in gives them to the admins' Silo servers. Silo asks only the providers in a
  library's list (**Admin › Libraries ›** a library's **Edit › Metadata › Provider Priority**
  shows **ratings**, ticked); it adds the plug-in's when the plug-in is installed or updated by
  hand, so after an automatic update install the plug-in again if it is missing. Tick them in
  Silo under **Admin › Settings › Library & Metadata › Ratings** (IMDb always shows) and run
  **Bulk Metadata Enrichment** (Admin ›
  Scheduled Tasks). That task skips titles that already have scores, so a source added later
  (Trakt's own after connecting Trakt, or a source just ticked) reaches them only when
  Silo asks about them again. **Check a title** (admins) asks MDBList and Trakt about one title
  by its IMDb or TMDB ID and shows each one's answer, what BadgARR had kept and what it now
  gives Silo; the new answers replace the kept ones. **Settings › Logs** notes each time Silo asks:
  how many titles, how many got each score, and whether the answers came from MDBList, Trakt
  or what BadgARR kept. Without it, the
  [Extra Ratings](https://github.com/jonatronnn/silo-extra-ratings) plug-in in Silo does the same
  with its own key; use one or the other.

Until you save this page, each profile's own rating badges stay as they were.

### Behind Nginx Proxy Manager

BadgARR adds its badges to Silo's web player and apps on port 7980. These steps give that port an
https address in [Nginx Proxy Manager](https://nginxproxymanager.com/) (NPM).

**First, in BadgARR**

1. Put BadgARR on NPM's Docker network: in its `.env`, set `BADGARR_NETWORK_MODE` to that network's
   name (`docker network ls` lists them), then redeploy.
2. Under **Settings › Connections › Silo's address**, enter Silo's own address, such as
   `http://silo:8080`, and as **Web player address** the https address people will open.

Then pick one of two ways.

**A new address for Silo with badges**

The simplest way. Silo's own address stays as it is; at the new one, everything goes through
BadgARR, video too.

1. In NPM, open **Hosts › Proxy Hosts › Add Proxy Host**.
2. Enter the new name, such as `silo-badges.example.com`, the scheme `http`, the forward hostname
   `badgarr` and the port `7980`. Turn on **Websockets Support**.
3. On the **SSL** tab, pick or request a certificate and turn on **Force SSL**. Save.
4. Open Silo at the new address, and enter it as the server in Silo's apps.

**The address Silo already has**

Nobody has to change anything, and video keeps going straight to Silo. NPM sends BadgARR only its
own files and the details of each title someone opens.

1. In NPM, edit Silo's proxy host. Leave its forward hostname and port on Silo.
2. On the **Advanced** tab (a gear in newer versions), add this below what is there:

   ```nginx
   # Silo's web player: BadgARR's two scripts
   sub_filter '</head>' '<script src="/__badgarr/rating-icons-settings.js"></script><script src="/__badgarr/silo-rating-icons.js"></script></head>';
   sub_filter_once on;

   location ^~ /__badgarr/ {
       resolver 127.0.0.11 valid=30s;
       set $badgarr http://badgarr:7980;
       proxy_pass $badgarr;
   }

   # Silo's apps: the details of a title, so BadgARR can add the badges
   location ~ ^/api/v2/catalog/items/[^/]+$ {
       resolver 127.0.0.11 valid=30s;
       set $badgarr http://badgarr:7980;
       proxy_pass $badgarr;
       proxy_http_version 1.1;
       proxy_set_header Host $host;
       proxy_set_header X-Real-IP $remote_addr;
       proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
       proxy_set_header X-Forwarded-Proto $scheme;
   }
   ```

3. Save, and check that the host still says **Online**. If it doesn't, take the text out again and
   save; Silo then works as before.
4. If Silo has more than one address in NPM, do the same for each.

Without the last `location`, the web player shows the badges but Silo's apps don't. If BadgARR is
not on NPM's Docker network, write its address in both places instead of `badgarr`, such as
`http://192.168.1.10:7980`. While BadgARR is stopped, title pages don't open at this address; the
rest of Silo works.

**Check it**

This asks for a title in a way BadgARR's proxy refuses, so the answer shows how far it got. Put in
your own address:

```bash
curl -s -o /dev/null -w '%{http_code}\n' -H 'X-Badgarr-Silo-Proxy: 1' https://silo.example.com/api/v2/catalog/items/x
```

| Answer | What it means |
| --- | --- |
| `508` | Right: the request reaches BadgARR. |
| `401` | It goes straight to Silo. The last `location` is missing, or it is on another proxy host. |
| `502` | NPM can't reach BadgARR. Check that it runs, that Silo's address is set in it, and that both are on the same Docker network. |

Then close Silo's app completely, open a title, go back and open it again: the first drawing can
take longer than the app waits.

## 7. See it in Silo

Open Silo: the posters now show the profile's badges and rating badges.

![Posters in a Silo library with BadgARR's badges](images/silo-library.jpg)

To change anything later, edit the profile in BadgARR and press **Sync now**, or **Apply** another
pack. Silo picks it up within a minute.

## 8. Studio: a set of your own

**Studio** builds a set from the [Kingsize Fusion Badges](https://github.com/kingsizew/badges)
template. Pick one of its seven styles, recolour its tiers and special tags, choose the plate's
shape and border, then **Apply** it or **Customize first**.

![Studio](images/studio.png)

## If something is wrong

Open **Settings › Logs** first. It shows each Silo server's last sync and the lines its
plug-in sent (plug-in 0.9.21 or later), the requests that failed in this browser (with what
refused them: a firewall such as CrowdSec in front of BadgARR, or BadgARR itself), and, for
admins, BadgARR's own lines since it started. Pick a server, **All** or **Problems**, or search
the lines; **Fold repeats** shows a run of the same line once with how many times it came. **Copy**
and **Download** give it all as text, with keys, sign-in codes, sync links and email names hidden.
**Support bundle** downloads one .zip for a bug report: the logs, your servers' last reports, what
your profiles set (without their images), BadgARR's version and which optional settings are on,
with IP addresses, the hosts in links and server names hidden too. Admins choose how long lines
are kept (**Keep lines for**, 30 days unless changed).

| What you see | What to do |
| --- | --- |
| BadgARR keeps restarting with a host folder as `/data` | The container runs as UID `65532`. Run `sudo chown 65532:65532` on the folder, or use a named volume. |
| The sign-in code never arrives | Until email is set up (**Settings › Connections › Email**), the code is in `docker logs badgarr`. |
| **Connect to Silo: Silo … did not answer in time** on the plug-in page | Silo was busy (a library scan, for example) or the plug-in reached Silo the long way round, through its public address. In **Set up once**, set **Silo address** to Silo's local address, such as `http://127.0.0.1:8090`. |
| The server stays **Waiting for Silo** in BadgARR | The plug-in hasn't checked in. Check its key in **Set up once**, and that Silo can reach the BadgARR address in the link. |
| Silo's web player shows the badges, but Silo's apps don't | Check the switch under **Rating Icons › Silo's apps**, and that the app is connected to the address shown there. With Nginx Proxy Manager, title details must go through BadgARR too: see [Behind Nginx Proxy Manager](#behind-nginx-proxy-manager). |
| A pack hosted on your own network won't open | Set `BADGARR_ALLOW_PRIVATE_FETCH=1`. |
| The plug-in says **Skipped …: that address is on a private network** | The badge image is hosted on your own network. Turn on **Allow badge images from private addresses** in **Set up once**. |
| The plug-in says **The plug-in signed in to Silo at …, but Silo's address is now …** | The Silo address changed, so the old sign-in is not sent to it. Press **Connect to Silo** to sign in again. |
| An amber **Your BadgARR address uses plain http** box on the plug-in page | Put BadgARR behind HTTPS (see [On the internet](../README.md#on-the-internet)). The connection still works meanwhile. |
| The server shows **Problem** and **Applied … in part** | Some badge images could not be downloaded. Those badges keep their current image, and the plug-in tries again by itself (after 1 minute, then less often), or press **Sync now**. |
| Sign-in says **the sign-in email could not be sent** and `docker logs badgarr` mentions STARTTLS | Your mail server offers no encryption on that port, so BadgARR won't send the code. Use port 465, or 587 with STARTTLS, or allow it under **Settings › Connections › Email** if the relay is on a network you trust. |
| BadgARR is on the internet | Put it behind HTTPS first: sync links are secrets. See [On the internet](../README.md#on-the-internet). |
| Something else | [Open an issue](https://github.com/LukeSkywalker68/BadgARR/issues). See [Bug Reports & Features](../README.md#bug-reports--features) for what to include. |

### Updating

```bash
docker compose pull && docker compose up -d
```

In Dockhand, redeploy the stack. Update the plug-in from Silo's plug-in catalog. Your accounts,
profiles and servers are kept in the `badgarr-data` volume.
