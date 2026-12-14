# Deploy

For a Debian 13 VM (tested shape: 1 vCPU, ~1 GB RAM, 30 GB disk).

## 0. A hostname

Caddy needs a real name to get an HTTPS certificate.

- **With a domain**: point `games.example.com` at the VM's IP.
- **Without one**: use an `sslip.io` name, which resolves to the IP it
  contains: `34-123-45-67.sslip.io` for `34.123.45.67`.

Give the VM a **static external IP** first (GCP console: External IP
addresses, or `gcloud compute addresses create collab-ip --region ...`) so
the name keeps working after a stop/start.

Allow inbound tcp 80 and 443 in GCP (VPC network > Firewall), or:

```sh
gcloud compute firewall-rules create allow-http-https --allow tcp:80,tcp:443
```

## 1. Copy the deploy folder to the VM

From the repo root on your machine:

```sh
scp -r deploy you@<vm-ip>:~/
```

## 2. Install Forgejo + Caddy

```sh
cd ~/deploy
sudo bash setup-forgejo.sh 34-123-45-67.sslip.io
```

It installs Forgejo and Caddy, writes `/etc/forgejo/app.ini`, starts both
services, and prints the remaining steps. Re-running is safe: it keeps an
existing `app.ini` and binary.

## 3. Create your admin account

```sh
sudo -u forgejo /opt/forgejo/forgejo admin user create \
  --admin --username you --email you@example.com \
  --password '<strong password>' --must-change-password=false \
  --config /etc/forgejo/app.ini
```

Open `https://<host>/`, log in, then **Settings > Applications > Generate
token** with the **admin** and **organization** scopes set to read and
write. Keep that token for step 4. You don't need to create any games:
the join server makes an organization (`games` by default) with a
`members` team, and every game made from the app lands there.

## 4. Deploy the join server

Build a Linux binary from the repo root:

```sh
GOOS=linux GOARCH=amd64 go build -o collab-server ./cmd/collab-server
scp collab-server you@<vm-ip>:~/
```

On the VM:

```sh
sudo useradd --system --home /var/lib/collab --shell /usr/sbin/nologin collab
sudo install -d -o collab -g collab /var/lib/collab
sudo install -d /opt/collab-server
sudo install -m 0755 ~/collab-server /opt/collab-server/collab-server

sudo cp ~/deploy/collab-server.service /etc/systemd/system/
sudo cp ~/deploy/collab-server.env.example /etc/collab-server.env
sudo nano /etc/collab-server.env      # public URL, organization, admin token, Pixel Lab token
sudo chmod 600 /etc/collab-server.env

sudo systemctl daemon-reload
sudo systemctl enable --now collab-server
```

Caddy is already configured to send `/api/join`, `/api/refresh`,
`/api/assets/*`, `/api/games/*`, `/api/library/*` and `/api/packs/*` to it
(`update-server.sh` keeps `/etc/caddy/Caddyfile` in step with
`deploy/Caddyfile`).

### Art generation (Pixel Lab)

Put the studio's Pixel Lab token (from pixellab.ai/account) in
`PIXELLAB_TOKEN` in `/etc/collab-server.env` and restart. Members never see
it: the app asks this server, and the server calls Pixel Lab. Empty means
art is off. There are no per-member limits; Pixel Lab stops at the
account's credit.

Every generation is recorded, with who, which game, what and what Pixel
Lab charged, in `/var/lib/collab/spend.jsonl`. Only someone on the VM can
read it:

```sh
collab-assets report                        # per member: total, this month, today
collab-assets report --by game              # or --by kind
collab-assets report --since 2026-12-01 --member sam
collab-assets report --csv > spend.csv      # every charge
collab-assets balance                       # what's left on the Pixel Lab account
```

### Sound, music and voices (fal.ai)

Put the studio's fal.ai API key (from fal.ai/dashboard/keys, an "API"
key) in `FAL_KEY` in `/etc/collab-server.env` and restart. It works like
the Pixel Lab token: only the server has it, and empty means off. Art and
sound are independent; either key can be set alone.

The same ledger records sound, music and voices (kinds `sound`, `music`,
`voice`). fal.ai doesn't report what a request cost, so these entries
hold the price from fal's model pages for what was asked: $0.0018 a
second of sound effect, $0.0002 a second of music, $0.02 per 1000
characters spoken. Check fal.ai's billing page for the real total.

### Third-party asset packs

The server keeps a curated catalog of free art and sound (tiles, sprites,
UI, sound effects, music) that members add to a game from the Assets tab.
The catalog is text: one `<id>.json` per pack with the publisher's page, the
archive URL, its `sha256`, the files to keep, and a preview. The pack files
are not stored up front: the first time someone adds a pack, collab-server
downloads the archive, checks the hash, and caches only the listed files in
`packs/cache/<id>/`. Later adds are served from that cache.

The catalog lives in `$COLLAB_PACKS`, or `$COLLAB_DATA/packs` when that is
empty. It needs outbound HTTPS to the publishers and no key. Add an entry
with the server binary on the VM (it can run while the server is up; the
server notices new entries):

```sh
collab-server packs inspect ~/kenney-tiny-dungeon.zip --id kenney-tiny-dungeon \
  --name "Tiny Dungeon" --kind tiles --author Kenney --license CC0-1.0 \
  --source https://kenney.nl/assets/tiny-dungeon \
  --archive "https://…/kenney_tiny_dungeon.zip" --prefix kenney_tiny_dungeon/ \
  > ~/kenney-tiny-dungeon.json
collab-server packs add ~/kenney-tiny-dungeon.json
collab-server packs list
collab-server packs warm kenney-tiny-dungeon   # fetch and cache it now
collab-server packs remove kenney-tiny-dungeon
```

`inspect` turns a zip you downloaded for inspection into the entry; it does
not keep the zip. It lists every allowed file and warns when the limits are
exceeded, so you can trim `files` before `add`.

A `pack.json` entry looks like this:

```json
{
  "id": "kenney-tiny-dungeon",
  "name": "Tiny Dungeon",
  "kind": "tiles",
  "author": "Kenney",
  "license": "CC0-1.0",
  "source": "https://kenney.nl/assets/tiny-dungeon",
  "archive": "https://kenney.nl/media/pages/assets/tiny-dungeon/…/kenney_tiny_dungeon.zip",
  "sha256": "…64 hex characters…",
  "archive_prefix": "kenney_tiny_dungeon/",
  "description": "16x16 dungeon tiles, characters and props.",
  "tags": ["dungeon", "16x16"],
  "files": [
    {"path": "Tiles/grass.png", "size": 1234},
    {"path": "LICENSE.txt", "size": 456}
  ],
  "thumb": "iVBORw0KGgo…"
}
```

Every entry needs an author, a license, a source page and an archive link.
The licenses that get in are `CC0-1.0`, `CC-BY-3.0`, `CC-BY-4.0`,
`OGA-BY-3.0` and `MIT`. Only `.png`, `.wav`, `.ogg`, `.mp3`, `.txt` and
`.md` files go in the manifest; limits are 200 files and 64 MB of kept
files. `docs/third-party-assets.md` has the curation workflow.

Only members with a forge account in the organization can read the catalog;
nobody can change it through the API. `warm` is optional but proves the
archive link and hash and makes the first Add instant. The cache is
disposable; the `<id>.json` files are the part to back up.

## 5. Check it

```sh
curl -s -o /dev/null -w '%{http_code}\n' -X POST https://<host>/api/join \
  -H 'Content-Type: application/json' -d '{"invite":"nope","name":"test"}'
```

`403` means the server is reachable and rejecting the bad invite.

## 6. Make an invite

```sh
collab-invite
```

`update-server.sh` (below) installs that command. It runs as the service
user with the service's settings, so the invite lands where the server
looks for it. Run it once per person.

Send the printed invite code to the new studio member along with
`collab.exe`. The app asks for it the first time it opens, and every game
on the server shows up. (Pasting the printed link works too.) The app
redeems codes on the server named by `StudioServer` in `app.go`; build with
`COLLAB_SERVER=https://...` for a different one.

## Updating

- Forgejo: replace `/opt/forgejo/forgejo`, then `sudo systemctl restart forgejo`.
- Join server: on the VM, `cd ~/collab && bash deploy/update-server.sh`
  (see below).
- Invites live in `/var/lib/collab/invites.json` and art spending in
  `/var/lib/collab/spend.jsonl`; back both up. The studio library
  (`/var/lib/collab/library/`) and the third-party catalog
  (`/var/lib/collab/packs/*.json`) are the other files worth backing up.
  `packs/cache/` is disposable: it re-downloads on the next Add.

### The join server

```sh
cd ~/collab && bash deploy/update-server.sh
```

From a git checkout of this repo on the VM. It pulls, builds, installs to `/opt/collab-server/collab-server` (the only
copy the service runs), removes stray builds, drops the old
`COLLAB_REPO_URL` setting (keeping its owner as `COLLAB_ORG`), installs
`collab-invite`, restarts the service and shows the log.
