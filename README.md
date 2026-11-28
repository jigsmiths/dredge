# dredge

[![ci](https://github.com/jigsmiths/dredge/actions/workflows/ci.yml/badge.svg)](https://github.com/jigsmiths/dredge/actions/workflows/ci.yml)

Download singles, albums and Spotify or ListenBrainz playlists as tagged FLAC into a music library, without a browser. A Go CLI, plus a server with a job queue, an HTTP API and a small web page to watch downloads.

**Status:** `resolve`, `get`, `scan` and `serve` work. Spotify and Monochrome are unofficial APIs and can change without notice.

## Usage

```sh
dredge resolve <link>           # list each track: have, need, no_match
dredge get <link>               # download what is needed
dredge search heart barracuda   # find a track by name, numbered
dredge search heart barracuda --get 2   # download result 2
dredge scan                     # index the library
dredge serve                    # API and web page on :8080
```

A link is a Spotify playlist, album or track, or a public ListenBrainz playlist (`https://listenbrainz.org/playlist/<id>`), such as a weekly recommendation; ListenBrainz needs no account. To fetch one song by name, `search` lists the downloadable recordings and `--get N` downloads the one you pick; nothing is chosen for you. A picked track goes to `Singles/` like MusicGrabber's, and dredge reads its release from Monochrome to tag the album, album artist, date, disc and track number, so Navidrome groups it properly. If that lookup fails, the track is still downloaded with the basic tags. `get` never overwrites a file and skips what the library already has, so rerunning it resumes. Ctrl-C stops cleanly and leaves no partial files.

Flags: `--music DIR`, `--singles-dir NAME`, `--workers N`, `--attempts N`, `--db PATH`, `--no-scan`.

| Env | Default | |
|---|---|---|
| `MUSIC_DIR` | `/music` | library root |
| `DREDGE_SINGLES_DIR` | `Singles` | singles folder under the root; `-` for none |
| `WORKERS` | `4` | parallel lookups and downloads |
| `PORT` | `8080` | `serve` listen port |
| `DREDGE_API_KEY` | unset | when set, `/api` needs it in an `X-Api-Key` header |
| `DREDGE_WANT_INTERVAL` | `24h` | how often `serve` looks for wanted tracks again; `0` only on request |
| `DREDGE_SLSKD_URL` | unset | slskd address, to look for wanted tracks on Soulseek |
| `DREDGE_SLSKD_API_KEY` | unset | slskd API key |
| `DREDGE_SLSKD_DIR` | unset | slskd's downloads folder, as dredge sees it |
| `DREDGE_NAVIDROME_URL` | unset | Navidrome address, for recommendation playlists |
| `DREDGE_SECRET_KEY` | unset | any long random text; encrypts the Navidrome passwords dredge stores |
| `DB_PATH` | per-user config dir | index database (the image sets `/data/dredge.db`) |

## The library

dredge fits a library that MusicGrabber, Lidarr and Navidrome already share.

- Playlist and single tracks go to `Singles/Artist/Title.flac`, as MusicGrabber files them.
- Albums go to `Artist/Album/01 Title.flac`.
- A Spotify playlist also gets `Singles/<name> (Spotify <id>).m3u` with relative paths, which Navidrome imports. Rerunning updates it. A ListenBrainz playlist gets no file: its tracks are filed as singles and that is all.
- `scan` reads FLAC, MP3, M4A and Ogg tags into a SQLite index of ISRC, title and artists. Opus files and untagged files under `Singles/` are indexed from their path. Hidden folders are skipped.
- A track counts as already there when an ISRC matches, or the title and an artist match. Live and remix versions count as different tracks.

Files are written 0644 in 0755 folders. Run as the user that owns the library (uid 1000 on Altair). `get` refuses to run if the music dir does not exist, so an unmounted volume is never filled by accident.

## Server and API

`dredge serve` queues links and works through them in the background, one job at a time with `WORKERS` tracks in parallel. Progress is kept in the database, so a restart picks up where it stopped. The web page at `/` takes a Spotify or ListenBrainz link or a song name (it lists results to pick from) and lists running jobs and history; click a job to see what is downloading, what is still to do and what passed.

| | |
|---|---|
| `GET /api/search?q=` | downloadable recordings for a query, one per ISRC: `isrc`, `title`, `artists`, `duration_ms` |
| `POST /api/jobs` | `{"url": "<spotify or listenbrainz link>"}` or a picked result `{"isrc", "title", "artists"}`; 202 and the job, or 200 and the existing job if that link is already queued or running; 400 for a bad link |
| `GET /api/jobs` | newest first, with per-status counts; `?status=done` filters |
| `GET /api/jobs/{id}` | the job and every track with its status |
| `POST /api/jobs/{id}/retry` | run a finished job again; it skips what is now in the library |
| `POST /api/jobs/{id}/cancel` | dequeue, or stop a running job and leave the rest undone |
| `DELETE /api/jobs/{id}` | forget a finished job; files are never touched |
| `GET /api/wanted` | tracks the catalogue did not have, newest first |
| `POST /api/wanted` | `{"title", "artists"}` to want a song search did not find; 201 |
| `POST /api/wanted/check` | look for every wanted track now; 202 |
| `DELETE /api/wanted/{id}` | stop looking for a track |
| `POST /api/scan` | re-index the library |
| `GET /api/recs` | recommendations now: users with their current playlists, how many files are on trial, kept and in the trash, and `due`, what is removed next |
| `POST /api/recs/check` | ask ListenBrainz now, then sync and expire; 202 |
| `GET /api/recs/settings` | recommendation users and settings, and `ready`: what is still missing, empty when nothing |
| `PUT /api/recs/settings` | `{"grace_days", "dry_run", "check_interval"}` |
| `POST /api/recs/users` | `{"navidrome_user", "navidrome_password", "listenbrainz_user", "follow"}`; 201, or 400 when Navidrome refuses the login or ListenBrainz does not know the user |
| `PUT /api/recs/users/{id}` | the same; an empty password keeps the stored one |
| `DELETE /api/recs/users/{id}` | forget a user; their Navidrome playlist is left alone |
| `GET /health` | liveness |

Job statuses are `queued`, `resolving`, `running`, `done`, `partial` (finished, but a track failed; retry it), `failed` (the link could not be fetched) and `cancelled`. Track statuses are `pending`, `downloading`, `done`, `have`, `duplicate`, `not_stocked`, `lossy_only` (Monochrome only has it as AAC), `no_match`, `ambiguous` and `failed`. A `done` job can still hold tracks that were not fetched, such as `no_match`; the counts say how many.

Tracks from a link that end `no_match` or `not_stocked` go on a wanted list, shown on the web page. A song search did not find can be added by title and artist below the results. dredge looks it up in Deezer's public catalogue for its exact title, length and ISRC, and later takes the recording with that ISRC. If Deezer has no single match, it is kept as typed, and stays wanted as `ambiguous` if the catalogue later has several versions. `serve` looks for them again every `DREDGE_WANT_INTERVAL`: one the catalogue now has is queued as a picked track, one the library now has is dropped, and the rest wait for the next look. `lossy_only` tracks are not kept, as search lists them and every look would fetch the same AAC.

A job or wanted track with `"origin": "recommendation"` is there for a recommendation playlist, not because someone asked for it; see Recommendations below. dredge remembers which files such a job downloaded and which tracks the playlist has, also when the track only arrives later from the wanted list or Soulseek. Once a link, a picked track or `dredge get` finds one of those files, it counts as asked for. A file the library already had is never counted as a recommendation's.

With the three `DREDGE_SLSKD_` settings, a wanted track the catalogue still lacks is looked for on Soulseek through [slskd](https://github.com/slskd/slskd), as a job of its own. Only a track with a known length goes (ListenBrainz does not know the length of every track): a FLAC qualifies when its length is within 5s, the file name is the title and an artist is in its path, and slskd reports 16 or 24 bit at 44.1kHz or more when it says. Users with a free slot are asked first, up to three. The file is checked for its real length, tagged from the wanted entry and filed as a single; slskd's copy is removed. dredge must be able to read and delete files in `DREDGE_SLSKD_DIR`. Soulseek files carry no ISRC, so a file converted from a lossy one can still pass.

With `DREDGE_API_KEY` set, send `X-Api-Key` on `/api` calls; the web page asks for it once. `/health` and the page itself stay open. Without a key every `/api` route is open, so keep dredge behind your own auth or on a private network. `serve` refuses to start if the music dir does not exist.

## Recommendations

With `DREDGE_NAVIDROME_URL`, `DREDGE_SECRET_KEY` and `DREDGE_API_KEY` set, the recommendations page (linked at the top of the web page) takes Navidrome users. Each has a Navidrome username and password, a ListenBrainz username and the playlist types to follow: `weekly-exploration`, `weekly-jams` or `daily-jams`. Saving logs in to Navidrome and looks the listener up on ListenBrainz first, so a typo is refused. The password is stored encrypted and no API returns it. Without `DREDGE_API_KEY` users cannot be saved, as anyone could then change them.

Every `check_interval` (6h unless changed on the page) dredge asks ListenBrainz for the playlists it made for each user and takes the newest of every followed type. A new one is queued as a job of its own, like a pasted link, and replaces last week's as the user's current playlist.

For each user and type, dredge keeps one public Navidrome playlist, owned by that user and named like `Weekly Exploration (barend)`. Every five minutes it sets the playlist to the tracks of the current recommendation that Navidrome has indexed, so tracks that arrive later from the wanted list are added on a later round. dredge cannot start a Navidrome scan, as that needs an admin, so a new file shows up after Navidrome's own scan. The playlist is found again by its id: renaming it in Navidrome is fine. dredge and Navidrome must see the library under the same root folder.

A recommendation is a trial. At every look at ListenBrainz, dredge also lets go of the files that were only tried. A file is removed only when all of this is true:

- dredge downloaded it for a recommendation, and the library did not have it before;
- no link, picked track or `dredge get` has found it since;
- no configured user has starred it in Navidrome;
- it is in no user's current playlist, and has not been for `grace_days` (14 unless changed);
- it is still the file dredge wrote, by its size;
- Navidrome has it indexed under the same path. A star is matched by path, so if Navidrome sees the library under another folder, nothing is removed and `unindexed` in `GET /api/recs` counts the files left alone.

A file someone moved, renamed or replaced is forgotten and never touched. If any user's stars cannot be read, nothing is removed in that round. Removing means moving the file to `.dredge-trash/` under the library root, which Navidrome and dredge both skip; a week later dredge deletes it from there. To get one back within that week, move it out of the trash by hand. `dry_run` is on until switched off on the page: dredge then only logs what it would remove.

## How it works

1. Spotify: an anonymous token from the embed page, then the web player's GraphQL API for playlists, albums and tracks of any length. ListenBrainz: its public API, which gives each track's title, artists, album and usually its length.
2. Monochrome: searched by artist and title; its results carry the ISRC and list only downloadable tracks. Matching needs the same title, a shared artist and a length within 5s.
3. The FLAC is streamed through a tagger (title, artists, album, album artist, track, disc, date, ISRC, cover) into a temp file, then renamed into place. Transient failures are retried.

Monochrome serves whatever quality it has, often 24-bit, so tracks are 25 to 95 MB.

## Development

Needs [just](https://github.com/casey/just), Go and [golangci-lint](https://golangci-lint.run/). Node 24 is only needed to build `web/`.

```sh
just setup          # once: point git at the repo hooks
just check          # gofmt, lint and tests, as CI and the pre-commit hook run them
just live           # smoke-test the real Spotify, ListenBrainz and Monochrome (network)
just build          # builds web/ then the binary
```

`just live` also syncs a playlist to a test Navidrome when `DREDGE_TEST_NAVIDROME_URL`, `_USER`, `_PASSWORD` and `_PATHS` (two library paths that server has indexed, comma-separated) are set. Use a throwaway server: it creates a playlist there.

Commits follow [conventional commits](https://www.conventionalcommits.org/) and are enforced by the hooks. After CI passes on `main`, the release workflow tags the next version with `svu` and publishes binaries and `ghcr.io/jigsmiths/dredge` with GoReleaser.

## License

MIT
