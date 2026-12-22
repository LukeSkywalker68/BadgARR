# BadgARR Trial for Jellyfin

A small test plug-in, not the finished one. It draws the same "4K" badge on every movie poster as Jellyfin sends it out, to see whether phone and TV apps show it. Your poster files are never changed.

Needs Jellyfin 12.4 or newer in the 12 series.

## Install

1. In Jellyfin, open **Dashboard > Plugins** and choose **Manage Repositories**.
2. Add this address: `https://raw.githubusercontent.com/LukeSkywalker68/BadgARR/jellyfin-trial/manifest.json`
3. Go back to **Plugins**, install **BadgARR Trial**, then restart Jellyfin.

## Remove

Uninstall **BadgARR Trial** under **Plugins**, restart Jellyfin, then delete the repository address.

## Licence

This branch, including the compiled plug-in, is under the GNU General Public License version 3 (see `LICENSE`), because Jellyfin plug-ins are built against Jellyfin's own GPLv3 libraries. The source code is in `source/`. The rest of BadgARR stays under its MIT licence.

BadgARR is not made or endorsed by the Jellyfin project.
