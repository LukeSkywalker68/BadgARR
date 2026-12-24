# Beta testing BadgARR

Thank you for testing! The beta is the newest work, before it is released. It runs the same way
as a release, but it may have bugs, and what you find helps fix them before everyone gets them.

This page says what to run, what to try, what to expect, and how to tell us what happened.

## 1. Before you start

- **Make a backup.** In BadgARR, open **Settings › Backups** (admins) and press **Make a backup now**.
  If the beta goes wrong, you can restore it, or go back to the release (step 5).
- **Note your versions.** BadgARR's version is at the bottom of the website's menu. The plug-in's
  version is on your server's tile under **Settings › Connections**. Silo's is in Silo under **Admin**.
- **Keep your secrets out of reports.** See [Screenshots and links](#4-screenshots-and-links).

## 2. Switch to the beta

The beta is the Docker image tagged `develop`. It changes when new work lands, so pull it again
before each round of testing.

- **Docker Compose**: set `BADGARR_TAG=develop` in your `.env` (or the stack's environment), then:

  ```bash
  docker compose pull && docker compose up -d
  ```

- **Dockhand**: set the stack's environment variable `BADGARR_TAG` to `develop` and redeploy with
  **Pull image** ticked.

Then hard-reload BadgARR in your browser (Ctrl+Shift+R, or Cmd+Shift+R on a Mac). The version at
the bottom of the menu now reads **develop**. To see exactly which beta you run, ask Docker for
its commit:

```bash
docker inspect --format '{{ index .Config.Labels "org.opencontainers.image.revision" }}' ghcr.io/lukeskywalker68/badgarr:develop
```

The Silo plug-in has no beta: keep the released plug-in, which updates itself from Silo's plug-in
catalog. When a test needs a newer plug-in, this page says so.

## 3. What to try

Try what you use, then the new features below. For each one, **what to expect** is what should
happen; anything else is worth a report.

### Sign in to Silo (new)

1. Open **Settings › Connections**, press **Add a Silo server** and pick **Sign in to Silo**.
2. Enter your Silo's `https://` address, a name and a profile.
3. **Sign in with a code**: press **Get a code**, then scan the QR code with your phone (or open
   Silo's activate page while signed in to Silo as an administrator), enter the code and press
   **Continue**.
4. Or try **Password** with your Silo administrator's username and password.

**What to expect:** within a few seconds of approving, BadgARR says **Connected**. The server
appears under **Settings › Connections**, and within a minute it shows **Synced**. In Silo, the BadgARR
plug-in's settings (**Set up once**) now hold a BadgARR key and a Silo API key. In Silo's API
keys you see a new key named **BadgARR plug-in (…)**. BadgARR keeps neither your password nor
Silo's sign-in.

**Worth reporting:** a code that never connects, an error you don't understand, a server that
stays **Waiting for Silo** for more than two minutes.

### A profile's history (new)

1. Open a profile, change something you can see (the badge size, a few studios), press **Save
   changes**, and open its **History** tab.
2. Pick the version before it. Its poster and the list show what going back changes.
3. Press **Go back to this version**, and look at a poster in Silo a minute later.

**What to expect:** the profile is what it was before your change, on the **Badges** tab and in Silo,
and the history has one more version, **Back to …**, so you can undo that too.

### Age ratings on title pages (new)

1. Open **Rating Icons**. Under **Title page badges**, check **Age ratings: first** (the country
   that wins when a rating fits several, such as 16 or PG) and press **Save rating icons**.
2. Open movies and shows from different countries in Silo's web player.

**What to expect:** the age rating chip (PG-13, TV-MA, 16, R-13…) shows the official mark of the
rating board it belongs to, from every country BadgARR knows. A rating several countries share
goes to the title's own country, then its original language, then the country picked first. A rating with no mark (NR, Not Rated) shows your profile's **Age rating**
badge image if that badge is on, otherwise Silo's own chip. A title without an age rating shows
none.

**Worth reporting:** a wrong mark (say, a German 16 shown as a Dutch 16), a rating you expected a
mark for, a mark that looks cut off or too small.

### The Silo windows (new look)

Open **Add a Silo server**, and a server's tile, in the dark and the light theme (**Settings ›
Account › Appearance**). **What to expect:** Silo's blue, red and orange bars behind the
settings, readable text everywhere, and on a phone a layout that fits the screen.

### Released in 0.9.23, worth a second look

- **Backups**: make one, download it, and restore it on a test copy if you have one.
- **Two-step sign-in** and **passwords**: **Settings › Security**. Keep your recovery codes.
- **Single sign-on**, if you set it up (**Settings › Connections**).

## 4. Screenshots and links

Screenshots help the most. Take the whole window, so the page and its menu show, and add an arrow
or a circle when the problem is small.

**Before you share a screenshot, hide (blur or black out):**

- Your **IP address**, your **email**, your Silo's and BadgARR's **addresses** if you'd rather keep
  them private, and your **avatar**.
- **Keys and links that work like passwords**: BadgARR keys and sync links (they contain
  `/sync/bgr_`), Silo API keys (they start with `sa_`), the Rating Icons add-on address (it
  contains `/rating-icons/bri_`), and any key or password you entered under **Settings › Connections**.
- **Codes**: sign-in and pairing codes, two-step codes and recovery codes, and **QR codes**, which
  carry a code too.

**Links to a page** are welcome, without your address: write `<badgarr>/#/ratings` or
`<silo>/item/…` rather than your real address. Never share a sync link, a key or an add-on
address, even in a private message: anyone who has one can use it. If you shared one by mistake,
make a new one (a server's **Make a new key**, or **New address** for the add-on on Rating Icons).

**Logs instead of screenshots of logs:** open **Settings › Logs** in BadgARR and press **Support bundle**.
It makes one .zip with the logs, your servers' last reports, your profiles' settings and the
versions, with keys, codes, links, email names, IP addresses and server names already hidden.
Attach it to your report. For Silo's side, copy the plug-in's lines from Silo's log and remove
keys and addresses yourself.

## 5. Going back to the release

Set `BADGARR_TAG` back to `latest` (or remove it), pull and redeploy, and hard-reload. Your
accounts, profiles and servers stay. If the beta changed something you want undone, restore the
backup you made in step 1 (**Settings › Backups**).

## 6. How to report

Open an issue at <https://github.com/LukeSkywalker68/BadgARR/issues>, one problem per issue, and
put **[beta]** at the start of the title. Include:

1. **What you did**, step by step, so someone else can do the same.
2. **What you expected**, and **what happened instead**: the exact message, if there was one.
3. **Versions**: BadgARR (`develop`, with the commit from step 2 if you can), the plug-in and Silo.
4. **Where**: browser and device (for example, Safari on iPhone), and the theme if it matters.
5. **Screenshots** (hidden as in step 4) and the **support bundle**.
6. **How often**: every time, sometimes, or once.

A short example:

> **[beta] Code sign-in stays "Waiting for approval"**
> I pressed Get a code on Settings › Connections › Add a Silo server, scanned the QR code with my phone and
> pressed Continue in Silo. BadgARR kept waiting for 5 minutes, then said the code expired.
> Expected: Connected. Versions: BadgARR develop (94526f8), plug-in 0.9.23, Silo 1.4.2.
> Chrome on Windows. Every time. Support bundle and two screenshots attached.

Ideas and "this was confusing" are welcome too: open an issue and say what you were trying to do.

**Security problems** (someone could reach what they shouldn't): don't post the details in public.
Open an issue that only asks for a private contact, and share the details there.
