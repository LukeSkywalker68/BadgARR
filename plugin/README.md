<p align="center"><img src="assets/logo.svg" width="128" alt="Badgarr logo"></p>

# Badgarr

*Poster badges and Kometa-style ratings for Silo — named in the spirit of the \*arr apps (Sonarr, Radarr…).*


Badgarr (formerly Nuvio Badge Importer) is a [Silo](https://github.com/Silo-Server) plugin that imports poster badge packs from
[nuviobadges.com](https://nuviobadges.com/#packs) — or any Nuvio badge JSON — into Silo's
**Poster badges** (Admin > Configure > Server > Appearance > Poster badges).

## What it does

Nuvio badges are regex filters on release names, each with an image. Silo's poster badges are
fixed badges (`resolution`, `hdr`, `audio`, …) whose values can each show an uploaded image.
The plugin bridges the two:

1. Shows every pack on nuviobadges.com (live, from the site's own index) as a card: a preview of
   its badges, name, creator, badge and group counts, a ☆ favorite, and whether it is
   **Enabled** on posters, **Downloaded** into Silo, **Saved** or **Selected**. Each card has
   **Apply badges** (one click) and **Preview & edit** (choose badges first). It also loads a pack
   URL, an uploaded `.json` file, or pasted JSON.
2. Runs each badge's regex against sample release names for every Silo value and proposes the
   most specific match — `4K` → `resolution` / `2160p`, `Dolby Vision` → `hdr` / `DV`,
   `DD+` → `audio` / `EAC3`, `x265` → `video_codec` / `H.265`, `IMAX` → `edition` / `IMAX`, and so on.
3. Shows the mapping so you can change or skip any row.
4. Uploads the images to Silo's badge image library and writes them into the server-wide
   Poster badges default (`defaults.card_overlays`), keeping every other setting as it was.

The page also has:

- **Badge size** — a slider from XX small (45%) to XX large (200%) with a live poster preview.
  From 75% up it sets Silo's own badge size for the server-wide default; Extra small and XX small
  redraw the imported badge images with smaller artwork, since Silo stops at 75%.
- **Rating badges** — IMDb, TMDB and Rotten Tomatoes (critics and audience) ratings with
  [Kometa's rating logos](https://github.com/Kometa-Team/Kometa/tree/master/defaults/overlays/images/rating),
  like Kometa's rating overlays. Silo shows each title's score beside the logo.
- **Imported badges** — every image the plugin imported, grouped by pack, showing which badge
  values use it. Select single images or a whole pack, pick the Silo badge value for each, and
  **Use selected on posters** — no upload needed — or delete them; **Free up space** deletes
  imported images no badge shows. Silo's badge image library holds at most 256 images (a limit in
  Silo itself), and each badge value shows one image, so older packs' images often sit unused.
- **Saved packs** — every import is kept in the plugin's own storage in Silo, outside the
  256-image library. **Choose badges…** opens a saved pack with every badge ticked so you can pick
  which to apply; remove a pack from Silo to free space.
- **Same-size badges** — every imported badge is trimmed of the empty border its pack left
  around the artwork, so badges from any pack look the same size in Silo.
- **Poster badges settings ↗** — a shortcut to Admin > Configure > Server > Appearance.

Badges with no Silo equivalent (streaming services, languages, debrid, SeaDex…) and text-only
badges are skipped: Silo draws its own text badges.

## Install

### From a plugin repository (recommended)

1. Admin > Plugins > Repositories > **Add repository**, URL:
   `https://github.com/LukeSkywalker68/silo-plugin-nuvio-badges/releases/latest/download/repository.json`
2. Install **Badgarr** from the catalog.

### Upload the binary

Download `plugin-<os>-<arch>` for your server from the
[latest release](../../releases/latest) and upload it in Admin > Plugins.

## Set up

1. Create an API key for an **administrator** account in Silo.
2. Admin > Plugins > Badgarr > settings: paste the key under **Silo API access**.
   Leave the server URL empty unless the plugin cannot reach Silo on its internal address.
3. Open **Badgarr** in the admin sidebar.

### Manage badges from a Badgarr website (optional)

[Badgarr](https://github.com/LukeSkywalker68/BadgARR) is a website (Docker) where you build badge
profiles and send them to one or more Silo servers.

1. In Badgarr, make a profile, add this server under **Silo servers** and copy its sync link.
2. Admin > Plugins > Badgarr > settings: paste it under **Badgarr sync link**.
3. The plugin checks the link every 10 minutes (or press **Sync now** on its page) and applies
   the profile when it changed, with the same steps as the Apply button.

When Badgarr locks the server, this page shows the sync status instead of the pack tools, the
apply / delete actions are refused, and images no badge shows any more are removed after each
sync so the 256-image library does not fill up. Badge size and rating badges still work here.

## Notes

- Silo's image library holds 256 images and each badge up to 32 value images; both limits are in
  Silo, so the plugin keeps inactive packs under Saved packs instead.
- Profiles that saved their own Poster badges keep their own setting; reset it in that profile to
  follow the new server default.
- With the combined `resolution_hdr` / `resolution_hdr_audio` badges turned on, Silo hides the
  separate badges that carry these images.
- Images belong to each pack's creator; check their license before you use them.

## Develop

```bash
make test
make build
```

Releases: push a `v*` tag. The workflow in `.github/workflows/release.yml` builds the binaries,
attests them, and publishes `repository.json` for Silo.
