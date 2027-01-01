# Changelog

What changed in BadgARR, the website and its Silo plug-in, since the first version of 16 December 2026. The newest version is first.

**The big steps**

| Version | What came |
| --- | --- |
| [0.9.42](#0942-31-december-2026) | A second design for the website |
| [0.9.39](#0939-27-december-2026) | The suggested age as a badge on title pages |
| [0.9.35](#0935-26-december-2026) | Christmas in Silo's web player |
| [0.9.33](#0933-25-december-2026) | Previews on a laptop, a phone, a Mac and a TV |
| [0.9.31](#0931-24-december-2026) | Profile history |
| [0.9.29](#0929-23-december-2026) | Sign-up page and invitations |
| [0.9.27](#0927-23-december-2026) | Badges and scores in Silo's own apps; review links and ranks |
| [0.9.24](#0924-21-december-2026) | Official age ratings of 40 countries, Kometa's logos, sign in to Silo from BadgARR |
| [0.9.23](#0923-20-december-2026) | Connections, alerts, backups, passwords and two-step sign-in |
| [0.9.22](#0922-19-december-2026) | Badges on the title pages of Silo's web player |
| [0.9.12](#0912-18-december-2026) | Extra ratings and the Reception look |
| [0.9.10](#0910-18-december-2026) | Rating Icons and the Silo proxy |
| [0.7.0](#070-16-december-2026) | The badge maker |
| [0.3.0](#030-16-december-2026) | Website and plug-in in one project |

## 0.9.45 (2 January 2027)

You can swipe the posters on the start page, and New Year in Silo's web player is drawn anew. Only the website changes; the plug-in works as before.

### New

- **Start page:** You can swipe the stack of posters, or drag it with the mouse: left for the next poster, right for the one before. It still rolls on by itself. Thin lines under the title show which poster is on top, and each one takes you to its poster.

### Changed

- **New Year:** The welcome screen in Silo's web player is drawn anew, with a row of pennants, a larger clock and a city of lit towers that fills the bottom of the screen. It fits a phone as well as a wide screen, and comes once more in browsers that already showed the first one. The garland is finer.
- **Classic:** The start page shows the stack of posters in place of the three in a row.
- **New design:** On a phone the poster is a little smaller, with the pack's name and buttons in the middle below it. **Apply to Silo** now fits on the first screen of a large phone.

## 0.9.44 (1 January 2027)

New Year comes to Silo's web player. Only the website changes; the plug-in works as before.

### New

- **New Year:** On New Year's Eve and in January, the Christmas look turns to gold. A welcome screen comes first: a clock strikes twelve over a city at night, and fireworks go up. After it, a golden garland with sparks, a golden glow and golden buttons stay on every page of Silo in a browser.
- **New Year:** The welcome screen shows once a year in each browser and closes by itself after about nine seconds, or with its button or Escape. It waits while a video plays and stands still for people who ask their device for less motion.

### Changed

- **Rating Icons:** **Christmas** is now called **Christmas and New Year**. It keeps its switch and its days, so New Year shows up to the last day you chose (6 January to start with). If Christmas is on, there is nothing to set.
- **New design:** The start page shows your posters as a stack instead of a gliding row. The one on top is tossed aside, the next one moves up, and the page takes on its colours. Pointing at the stack or pressing pause stops it. Classic keeps its row of posters.

## 0.9.43 (31 December 2026)

Fixes for syncs, alerts and unsaved changes. Update both the website and the plug-in.

### Changed

- **Website:** BadgARR asks before you leave a profile or Rating Icons with unsaved changes.
- **Alerts:** A server counts as quiet once its next check is overdue. One that checks every 15 or 60 minutes no longer sends false alarms, and neither does a restart of BadgARR.
- **Alerts:** An alert that could not be sent is tried again every minute.

### Fixed

- **Paused servers:** What you save during a pause gets to Silo after it, and so does a new check interval. If you did this before, press **Sync now** once on the plug-in's page.
- **Plug-in:** **Remove images from earlier packs** removes them from every badge, also from those the new pack has no image for. If that is more than half of your badges, the removal guard asks first.
- **Plug-in:** **Sync now** still goes through when BadgARR did not answer at first.
- **Plug-in:** A full image library clears itself when **Remove badge images Silo no longer uses** is on, as it is by default.
- **Plug-in:** A sync that fails late waits before it uploads everything again.
- **Plug-in:** The reason for a failed sync also shows when many images failed.
- **Plug-in:** The removal guard counts only the badges you see.
- **Profiles:** **Recolour** leaves out badges made from your own picture. It replaced them with an empty plate.
- **Profiles:** **Use the pack's** no longer blanks the page when the pack did not load.
- **Profiles:** **Silo's order** changes the order in Silo too.
- **Applying a pack:** Badges you turned off stay off, and hidden values and the badge order stay too.
- **Rating Icons:** Changes you make while it saves are kept.
- **Connections:** A failed check no longer closes a server's window before you copied its new key.
- **Sign-in:** The browser's Back button no longer leads to an empty page, and signing in returns to the page you came from last.

### Security

- **Alerts:** A failed alert no longer writes a webhook's address, which is its secret, to the logs and the support bundle. If you shared a bundle that shows one, make a new webhook.

## 0.9.42 (31 December 2026)

A second design for BadgARR's website, if you want one.

### New

- **Website:** A design that shows the packs like films. Badges glide by on your own posters, with a dimmed wall of them behind, and each collection of packs has its own row. Choose it under **Settings › Account › Appearance › Design › New**. Classic stays the default, and each browser keeps its own choice.
- **New design:** A profile and Rating Icons show one part at a time, with the preview beside it. On a phone, the menu is at the bottom and **Save** stays in reach.

### Changed

- **Website:** When you come back to a page, your posters are there at once.

### Fixed

- **Sign-in:** Opening or reloading BadgARR at its sign-in address while you are signed in no longer shows an empty page.

## 0.9.41 (30 December 2026)

BadgARR has a new logo: Captain Badger.

### Changed

- **Logo:** A pirate badger with a play button for an eye, in blue, red and orange. You see him on the website, in the browser tab, on the plug-in's page and in Silo's list of plug-ins.

## 0.9.40 (27 December 2026)

The Reception look stays when you pick a season.

### Fixed

- **Title pages:** Picking a season of a series no longer brings back Silo's own ratings and age rating label. Silo now opens seasons inside the series' page, and BadgARR follows it there.
- **Title pages:** The ratings no longer flash while an episode loads.

## 0.9.39 (27 December 2026)

The suggested age is a badge too.

### New

- **Title pages:** Silo's plain "Common Sense 11+" label becomes a badge like the year and runtime: a grown-up and a child, with the age. Point at it to see who suggests it. It shows for profiles that have **Show advisory age** on in Silo.

## 0.9.38 (26 December 2026)

A title's ratings stay on one row, and the ranks are easier to read.

### Changed

- **Reception:** A long row of ratings moves closer together, and then gets a little smaller, before it wraps. On a phone it can still take more than one row.
- **Reception:** The ranks (Top 250, Popular, Streaming, Most voted) are as big as the IMDb rating above them.

### Fixed

- **Rating icons:** The rating logos could be missing for a minute after BadgARR started, when the first visitor left the page early.

## 0.9.37 (26 December 2026)

Certified Fresh and Verified Hot can be read.

### Changed

- **Reception:** The Certified Fresh and Verified Hot badges are twice as tall, near the size of Metacritic's Must-See badge.

### Fixed

- **Reception:** All scores stand at one height, and so do the vote counts, whatever the size of their icons.

## 0.9.36 (26 December 2026)

Scores open the right page, and movie posters can be larger.

### New

- **Title pages:** **Movie poster** on Rating Icons: Silo's size, or Large, up to 320 pixels wide.
- **Christmas:** A title's Play button gets snow and a Santa hat while Christmas is on.

### Changed

- **Privacy:** When it downloads packs and images, BadgARR names only itself and its version. Before, it also sent the address of its GitHub page.

### Fixed

- **Reception:** Rotten Tomatoes and Metacritic scores open the title's own page, as MDBList names it. Before, many opened a search.

## 0.9.35 (26 December 2026)

Christmas comes to Silo's web player.

### New

- **Christmas:** A switch on Rating Icons puts lights, falling snow, a red and green glow and red buttons on every page of Silo in a browser, each year between two days you choose (1 December to 6 January to start with). It is off until you turn it on.
- **Christmas:** It takes no clicks, goes away while a video plays, and stands still for people who ask their device for less motion.

## 0.9.34 (25 December 2026)

The profile page fits a phone.

### Fixed

- **Profiles:** The Badge coverage table was wider than a phone, so the whole page scrolled sideways. Where it doesn't fit, each badge now has its numbers below its name.

## 0.9.33 (25 December 2026)

Previews show your titles on the devices you watch on.

### New

- **Rating Icons:** The preview shows a title on a laptop, as in Silo's web player, and Silo's apps on a phone, a Mac and a TV, with your own profile's images.
- **Plug-in:** Its page in Silo shows one of your own titles the same way, with its backdrop and logo.

### Changed

- **Plug-in:** The top of its page is tidier, with Help beside Licences.

### Fixed

- **Previews:** Scores on a poster stand on the plate Silo draws behind them, in the style you chose in Silo. Before, they had none, and TMDB showed as a percentage.

## 0.9.32 (25 December 2026)

A new start page, with your posters in turn.

### New

- **Start page:** A carousel turns through posters as Silo shows them, with the featured pack's badges and the title's scores. A button stops it, and it stays still for people who ask for less motion.

### Changed

- **Start page:** Only the name of the movie or show is under its poster, no file name.

### Fixed

- **Previews:** A TV show appears once, by its name, not once for every episode. A season added at once no longer pushes out your other titles.

## 0.9.31 (24 December 2026)

Profiles remember what they were.

### New

- **Profiles:** A History tab keeps the last 30 versions of a profile, with what changed in each. Compare one with the profile as it is, go back to it, or keep it as a profile of its own.
- **README:** A picture of Silo with BadgARR's badges on a laptop, a tablet and a phone.

## 0.9.30 (24 December 2026)

Big profiles open quickly.

### Changed

- **README and guide:** New pictures of Silo, BadgARR and the plug-in, and the compose file shows without a click.

### Fixed

- **Speed:** A profile with 150 badges held up its own page and the rest of the site while all of them were drawn. Each preview is now ready in about a tenth of the time, and a badge is drawn only once you scroll near it.

## 0.9.29 (23 December 2026)

People can sign up, and you decide who.

### New

- **Sign-up:** The sign-in page leads to a sign-up page: username, email, password and an invite code. A 6-digit code sent to the address confirms it before the account is made.
- **Invitations:** Under **Settings › Invitations** an admin makes a link for one person (7 days, single use), which BadgARR can email, or an invite code for several people, with a label and a limit.

## 0.9.28 (23 December 2026)

Titles without a logo get their badges in Silo's apps too.

### Fixed

- **Silo's apps:** A title without a logo picture had no badges in Silo's apps. BadgARR now draws its name in type and puts the badges underneath. A name in letters other than Latin keeps Silo's own text.

## 0.9.27 (23 December 2026)

Badges and scores reach Silo's own apps, and every score leads to its review.

### New

- **Silo's apps:** The title pages of Silo's phone, tablet, Mac and TV apps can show your badges, the scores and the ranks. BadgARR draws them into the title's logo picture through the Silo proxy, so nothing changes in the app. Off until you turn it on under **Rating Icons › Silo's apps**, with a preview for each device.
- **Reception:** Every score and rank opens the title on its review site in a new tab.
- **Reception:** A line of ranks beside the IMDb Top 250: IMDb's popularity chart, JustWatch's streaming charts and MDBList's most voted, each with its own switch.
- **Reception:** Metacritic's own Must-See badge (Must-Watch for TV) on a title that earns it, and its score in green, yellow or red.
- **Guide:** How to run Silo with badges behind Nginx Proxy Manager.

### Changed

- **Reception:** Certified Fresh also needs 80 reviews for a movie or 20 for a series. Verified Hot needs 500 ratings, and is for movies only.

### Fixed

- **Title pages:** Picking another edition or version of a title now changes its badges with it. Before, the badges of the best file stayed, beside Silo's own text for the one you picked.

## 0.9.26 (22 December 2026)

Set BadgARR up on its website instead of in Docker.

### New

- **Connections:** An admin sets up the MDBList, Trakt and TMDB keys, BadgARR's and Silo's addresses, email, and sign-in with Google, GitHub or OpenID Connect on the website. It works at once, without a restart, and is used instead of Docker's settings. **Remove** goes back to those.
- **Connections:** `badgarr settings-reset` undoes a setting that locks you out.
- **Plug-in:** Its page shows a title's poster and web player with your badges, in place of a list of what is on and off.

### Changed

- **Settings:** Connections and Logs are part of Settings.
- **Plug-in:** It shows BadgARR's own address, and never an IP address.

## 0.9.25 (21 December 2026)

Episodes get the date badge.

### Fixed

- **Title pages:** An episode's air date is a calendar badge, as the year is on a movie. Before, it stayed Silo's plain text.

## 0.9.24 (21 December 2026)

Official age ratings, Kometa's logos, and an easier way to connect Silo.

### New

- **Age ratings:** Title pages in Silo's web player show the official mark of the rating board, for 40 countries, from MPA and BBFC to MTRCB and KMRB. When several countries share a rating, the title's own country decides, and then the one you put first.
- **Age ratings:** A rating of 19 shows the country's own 19, or else its adult rating. Titles without a rating get a Not Rated mark.
- **Connect Silo:** Sign in to Silo from BadgARR with a code on Silo's activate page, its QR code, or your administrator's password. BadgARR adds the server, sets up the plug-in, and signs out again. It keeps neither the password nor the sign-in.
- **Kometa's logos:** Streaming, network and studio logos from Kometa, for a whole section at once, one at a time, or in the badge maker. They need no TMDB key. **Kometa logos only** leaves out every studio or network without one.
- **Made badges:** Pick the colours of the plate, text and border when you make the missing badges, and recolour them later.
- **Title pages:** Silo's season and episode counts are badges too.
- **Title pages:** Studio and Network can show on title pages only, and stay off the posters.
- **Extra ratings:** IMDb and Rotten Tomatoes scores as well, so you need no other ratings plug-in for them.
- **Extra ratings:** **Check a title** shows what MDBList and Trakt answer for one title, and the log says what Silo asked for.
- **Guide:** A page for people who test the next version.
- **Licences:** Everything BadgARR ships with has its licence, on the website, in the plug-in and in the Docker image.

### Changed

- **Speed:** Silo's pages load faster through the Silo proxy. The browser keeps BadgARR's scripts until something changes, and loads only the age rating mark a title shows.
- **Add-on:** The Tampermonkey add-on can run on your Silo's address only, instead of on every website.
- **Connections:** The windows for a Silo server have Silo's own colours.

### Fixed

- **Profiles:** The page now counts every image toward the 32 Silo takes for a badge. Before, it could offer more than fit, and saving failed ("studio has 36").
- **Error messages:** When BadgARR's database fails, the page says so. Before, it could say that you have too many profiles, that a code was sent too often, or that a server does not exist.

### Security

- **Error messages:** An error inside BadgARR no longer shows its technical details on the page. They are in the log.

## 0.9.23 (20 December 2026)

Connections, alerts, backups, and more ways to sign in.

### New

- **Connections:** Your Silo servers as tiles, each with its state and a window for its name, profile, syncing and activity.
- **Connections:** An admin can enter and test the MDBList, Trakt and TMDB keys on the website.
- **Syncing:** Pause a server, choose how often it checks, and see what a sync would change before you start it. A sync that would remove more than half of Silo's badge images waits for your OK.
- **Alerts:** A message through ntfy, Pushover, Discord, a webhook or Healthchecks when a server goes quiet, a sync fails or the plug-in has an update.
- **Backups:** A copy of the database every night, or whenever you want. Download it, or restore it, with a safety copy made first.
- **Sign-in:** Usernames, an optional password, and single sign-on with any OpenID Connect provider, such as Authentik, Authelia or Keycloak.
- **Sign-in:** Two-step sign-in with an authenticator app and recovery codes. Adding it, or a first password, needs a sign-in from the last 15 minutes.
- **Security settings:** See the browsers that are signed in to your account, and sign them out.
- **Profiles:** Export, import and duplicate a profile, and see how much of your library its badges cover.
- **Logs:** Filter, search, fold repeats, and make a support bundle for a bug report. Secrets and addresses are hidden in it.
- **Themes:** Light, dark, or as your device has it.

### Fixed

- **Profiles:** **Sync now** could hang on Saving with a large profile. Only the images that changed are sent now.

## 0.9.22 (19 December 2026)

Your badges on the title pages of Silo's web player.

### New

- **Title pages:** A row of badges above the ratings, with the same images as on your posters: resolution, HDR, sound, codec, language, studio or network, and more.
- **Title pages:** The year, runtime and age rating are badges as well. Both kinds have their own size, and Rating Icons shows a preview.
- **Profiles:** Choose the order of the badges in each corner and on each edge. This needs plug-in 0.9.22.

### Fixed

- **Profiles:** Badges stand in Silo where the profile page shows them. Before, a badge you had never moved could stay in its old place.

## 0.9.21 (19 December 2026)

Problems in one place.

### New

- **Logs:** A page with each server's last sync, what its plug-in logged, the requests that failed in your browser and, for admins, BadgARR's own lines. Copy or download them for a bug report. Keys, codes, links and names in email addresses are hidden.

### Changed

- **Error messages:** A request that CrowdSec or Cloudflare refused in front of BadgARR says so.

## 0.9.20 (19 December 2026)

Turn each badge on or off.

### New

- **Profiles:** Every badge has an **In Silo** choice: on, off, or on when it has an image. This needs plug-in 0.9.20.
- **Profiles:** The same choice for Silo's badges without images, such as Year, Runtime, Subtitles and Multi-audio.

### Changed

- **Profiles:** Age rating starts at the bottom right, as in Silo.

## 0.9.19 (19 December 2026)

Large profiles save behind a web firewall.

### Fixed

- **Profiles:** Saving a profile with many made badges, or syncing it, failed with error 403 behind a web firewall such as CrowdSec's.

## 0.9.18 (19 December 2026)

Studios and networks show up again.

### Fixed

- **Plug-in:** Silo can ask which viewer profile a request is for. The plug-in did not say, so BadgARR got no sample titles, and a profile had no Studio or Network section. It now uses the account's main profile.

## 0.9.17 (19 December 2026)

New pictures in the guide.

### Changed

- **Guide and README:** Pictures of the Reception look in Silo, and of the Studio and Network badges.

### Fixed

- **Profiles:** Long names, such as Warner Bros. Pictures, wrap to a second line.

## 0.9.16 (19 December 2026)

A pack's streaming badges find their networks.

### New

- **Profiles:** A pack's streaming badges (Netflix, Max, Disney+ and others) go on the networks and studios of your library by name.
- **Profiles:** **Hide values without an image** for Age rating, Language, Studio and Network, so that Silo shows nothing there instead of text. This needs plug-in 0.9.16.

### Fixed

- **Title pages:** With the Reception look, a movie's poster starts level with its title or logo.

## 0.9.15 (19 December 2026)

Badges for more than the details of a file.

### New

- **Profiles:** Images for Silo's Age rating, Language, Studio, Network and Show status badges. Studios and networks come from your own library. This needs plug-in 0.9.15.
- **Badge maker:** **Make the missing** draws languages with their flag, and studios and networks with the company's logo from TMDB.

### Changed

- **Reception:** Metacritic's Must-See or Must-Watch is named beside the Top 250 rank.
- **Reception:** Roger Ebert's thumb is easier to see.

### Fixed

- **Extra ratings:** A Trakt Client ID added later also reaches titles that were looked up before.
- **Extra ratings:** Trouble with Trakt shows on the Rating Icons page and in the log.

## 0.9.14 (18 December 2026)

Roger Ebert's own thumb.

### New

- **Rating Icons:** Roger Ebert has the thumb of rogerebert.com as its official icon, up from 3 stars of 4 and down below that. MDBList's thumbs are the alternative.

## 0.9.13 (18 December 2026)

A smaller Reception look, and a guide to the new pages.

### New

- **Rating Icons:** An icon for Roger Ebert's score, with a size of its own.
- **Guide:** Rating Icons, Settings and the new Packs page, with pictures.

### Changed

- **Reception:** It takes about half the room it did, and follows the overall icon size.

## 0.9.12 (18 December 2026)

More scores, and a new look for them.

### New

- **Extra ratings:** With an MDBList key, the plug-in gives Silo the scores of Metacritic, Letterboxd, Trakt and Roger Ebert. A Trakt Client ID takes Trakt's score from Trakt itself.
- **Reception:** Title pages in Silo's web player can show the scores in a block like MDBList's, with large numbers, their scale, the votes and the IMDb Top 250 rank.

## 0.9.11 (18 December 2026)

The Silo proxy works behind another proxy.

### Fixed

- **Silo proxy:** Behind Nginx Proxy Manager or a tunnel, Silo now learns the visitor's own address and that the page is https.

## 0.9.10 (18 December 2026)

Rating Icons, one set for all your Silo servers.

### New

- **Rating Icons:** Choose the logo of each review site: the official one, the alternative, text or nothing, each at its own size. For IMDb, TMDB, Rotten Tomatoes, Metacritic, Letterboxd, Trakt and TheTVDB.
- **Rating Icons:** Certified Fresh, Verified Hot and Must-See from a score you choose, and the IMDb Top 250 rank.
- **Silo proxy:** BadgARR can also serve Silo's web player, with your rating icons in it for everyone who opens Silo there. Nothing has to be installed in the browser. An add-on for one browser is the other way.
- **Settings:** One page for your account and your Silo servers, with how their last syncs went.

## 0.9.9 (18 December 2026)

A new look for the website.

### New

- **Rating badges:** The official logos of IMDb, TMDB and Rotten Tomatoes, or the icons mdblist.com uses, beside Kometa's.
- **Start page:** A card shows the most popular packs on real releases, and a banner shows them on posters, your own once you connect Silo.

### Changed

- **Website:** A dark plum theme with purple accents, and a large pack search at the top.

### Fixed

- **Previews:** Your Silo titles leave the page as soon as you sign out.

## 0.9.8 (17 December 2026)

Newer building blocks, and three fixes in the plug-in.

### Fixed

- **Plug-in:** When it is busy with other badges, it tries again after a minute. Before, that took 10 minutes.
- **Plug-in:** Clearer messages about rating logos, and when an address is not BadgARR's.

### Security

- **Plug-in:** Newer versions of the parts it is built from, without the known issues of the old ones.

## 0.9.7 (17 December 2026)

No address to type in.

### Changed

- **Setup:** `BADGARR_BASE_URL` is optional. BadgARR uses the address you open it at. Set it only for sign-in with GitHub or Google, or when a proxy hides the address.

## 0.9.6 (17 December 2026)

Steadier syncing and sign-in, after a review of the code.

### Fixed

- **Pairing:** When the answer gets lost on the way, the plug-in can get it again for 2 minutes, and Cancel always works.
- **Syncing:** Unlinking stops a sync before it writes anything more. A report that didn't arrive is sent again with the next check.
- **Syncing:** A new name for a server reaches its plug-in.
- **Plug-in:** Its page shows the badge size Silo really uses.
- **Previews:** Rating logos have the size Silo gives them, and a poster that could not be fetched is tried again.
- **Badge maker:** A very wide picture beside text fits instead of being cut off.

## 0.9.5 (17 December 2026)

A safer and steadier BadgARR, after two reviews of the code.

### New

- **Docker:** A `develop` image for people who want to test the next version.

### Fixed

- **Syncing:** When an image fails to upload, its badge keeps the image it has, and the plug-in tries again by itself.
- **Syncing:** A profile in which you only moved badges is applied too.
- **Packs:** Packs without groups open.
- **Profiles:** What you change while a profile is being saved is kept.
- **Profiles:** One badge that can't be drawn no longer stops the whole profile.
- **Rotten Tomatoes:** Scores below 10% show right.

### Security

- **Plug-in:** A tampered BadgARR address could run its own code on Silo's admin page while you paired. The plug-in now opens only the website's own approval page.
- **Plug-in:** Badge images are no longer fetched from addresses in your own network, unless you allow it in its settings.
- **Plug-in:** A sign-in to Silo is used only at the address it was made for.
- **Website:** A hostile pack can no longer keep the server busy.
- **Website:** Sign-in codes are never emailed without encryption, unless you allow it or the mail server is on the same machine.
- **Website:** Only a proxy you trust can say which address a visitor has.

## 0.9.4 (17 December 2026)

Security updates.

### Security

- **Docker and plug-in:** Built with the newest Go. The plug-in of 0.9.3 was built with a version that had 54 known security issues.
- **Docker:** A newer base image, with current certificates and time zones.

## 0.9.3 (17 December 2026)

A step-by-step guide.

### New

- **Guide:** From nothing to badges on Silo's posters in eight steps, with pictures and help when something goes wrong.

### Changed

- **Plug-in:** The address of its repository for Silo is `https://raw.githubusercontent.com/LukeSkywalker68/BadgARR/main/repository.json`. The one with `/silo/` in it, of 0.7.1 to 0.9.2, is gone.

### Fixed

- **Docker:** `BADGARR_ALLOW_PRIVATE_FETCH` reaches the container. Before, setting it did nothing.

## 0.9.2 (17 December 2026)

Safer with pictures from others.

### Security

- **Badges:** A small file that claims to be a huge picture can no longer use up the memory of the server or your browser. BadgARR checks a picture's size before it opens it.

## 0.9.1 (17 December 2026)

Fixes for Pack style.

### Fixed

- **Badge maker:** Closing **Make the missing** stops it. A badge that can't be made no longer stops the others, and the window names it.
- **Badge maker:** The letters in a template's preview are spaced as they should be.
- **Badge maker:** A new badge opens on **Pack style** only when the pack has something there.
- **Previews:** Two different movies with the same name no longer count as one.

## 0.9.0 (16 December 2026)

Make the badges a pack lacks, in the pack's own look.

### New

- **Badge maker:** A **Pack style** tab makes a badge in the look of the pack: two of its own badges side by side, its creator's template, or a matching look.
- **Badge maker:** **Make the missing** makes every badge a section lacks in one go, with a preview.

### Fixed

- **Previews:** A title that Silo lists twice shows once.

## 0.8.0 (16 December 2026)

A badge maker full of pictures.

### New

- **Badge maker:** Start from any badge of any pack, a streaming logo, one of 1,500 icons, a flag or your own picture.
- **Badge maker:** Resize a picture, round it, turn it one colour, or make it brighter or darker.
- **Badge maker:** Seven more fonts.

## 0.7.1 (16 December 2026)

A steady address for the plug-in.

### Changed

- **Plug-in:** Its repository for Silo has an address on raw.githubusercontent.com that every release updates.

## 0.7.0 (16 December 2026)

Make your own badges.

### New

- **Badge maker:** When a pack has no badge for a value, **Make** opens a maker with 26 looks, 11 fonts, outline, shadow, glow, icons, your own image, colours and gradients, drawn live. It follows the maker of FR Badges.
- **Badge maker:** Edit a badge you made, use it for other values, or download it.

## 0.6.1 (16 December 2026)

One setting less.

### Changed

- **Profiles:** The settings for Silo's text badges are gone, as they changed nothing you could see in Silo.

## 0.6.0 (16 December 2026)

Studio, and badges of one size.

### New

- **Studio:** Build a badge set from the Kingsize Fusion Badges template, in seven styles and your own colours, and apply it in one click.
- **Profiles:** **Same size for every badge** redraws a whole pack at one size, with a plate behind logos that have none.
- **Profiles:** Settings for Silo's text badges. Version 0.6.1 took them out again.

### Fixed

- **Previews:** A poster is never blank. A title without a picture gets a drawn cover.

## 0.5.0 (16 December 2026)

Set the plug-in up once.

### New

- **Plug-in:** Two keys in its settings, one from BadgARR and one from Silo, connect it for good, without signing in or pairing.
- **Plug-in:** Its preview shows a random title from your library, with a Shuffle button.

### Changed

- **Previews:** The website starts on a random poster from your Silo.

## 0.4.2 (16 December 2026)

Approval windows close by themselves.

### Changed

- **Pairing:** Connecting to Silo and pairing open in a small window that closes itself once you approve. The plug-in then says what it is connected to, and what comes next.

## 0.4.1 (16 December 2026)

One way to connect.

### Changed

- **Plug-in:** It connects by signing in to Silo and pairing. The API key and the sync link are gone from its settings. A link saved there is taken over.

## 0.4.0 (16 December 2026)

Apply a pack in one click, and see it on your own posters.

### New

- **Packs:** **Apply** puts a pack on your Silo servers, within a minute.
- **Previews:** Your own newest Silo titles, with their posters, file names and scores.
- **Profiles:** Choose the place of each badge on the poster.

### Fixed

- **Website:** After signing in you are back on the page you came from, and the layout fits a phone.

## 0.3.0 (16 December 2026)

The website and the Silo plug-in become one project, BadgARR.

### New

- **Plug-in:** It is part of BadgARR now. It signs in to Silo, pairs with the website by a code, applies the profile you picked, and shows what Silo's posters show.
- **Profiles:** The badge size and the rating badges are part of a profile, with a live preview on a poster.

### Changed

- **Website:** Rebuilt in React, for the website and the plug-in's page.
- **Releases:** One version for both, the website's Docker image and the plug-in.

## 0.2.0 (16 December 2026)

Profiles, and a link to Silo.

### New

- **Profiles:** Make a profile from any pack. Each badge is matched to the value it stands for in Silo, and you can change every one.
- **Silo servers:** Add your servers, pick a profile for each, and lock them so that badges change only in BadgARR. A secret link connects the plug-in.

## 0.1.1 (16 December 2026)

A first new look.

### Changed

- **Website:** A sidebar, tabs at the bottom on a phone, and cards of one size. A pack's page has a live preview on a poster.
- **Docker:** All settings can come from the stack, for Dockhand and Portainer, and it needs no network of its own.

### Fixed

- **Website:** After an update the browser no longer runs the old version.

## 0.1.0 (16 December 2026)

The first version of the website.

### New

- **Packs:** Every pack that nuviobadges.com lists, with a preview, filters, search and sorting.
- **Live test:** See which badges of a pack light up for a sample release, or for your own file name.
- **Favorites:** Star the packs you like.
- **Sign-in:** With GitHub, Google or a code by email. The first account is the admin.
- **Docker:** One image to run it yourself.

## The plug-in before 0.3.0 (15 and 16 December 2026)

The Silo plug-in is a day older than the website. It began as Nuvio Badge Importer, a project of its own, and could already:

- Import packs from nuviobadges.com into Silo's poster badges, SVG and GIF badges included.
- Set the badge size, from 45% to 200%, and bring badges of different sizes to one height.
- Add rating badges for IMDb, TMDB and Rotten Tomatoes with Kometa's logos.
- Keep imported packs, and delete images Silo no longer uses, as Silo's library holds 256.
- Follow a profile from the website through a sync link.
