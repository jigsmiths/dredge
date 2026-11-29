# dredge

[![ci](https://github.com/jigsmiths/dredge/actions/workflows/ci.yml/badge.svg)](https://github.com/jigsmiths/dredge/actions/workflows/ci.yml)

Download singles, albums and Spotify or ListenBrainz playlists as tagged FLAC into a music library, without a browser. dredge is a Go CLI and a server with a job queue, an HTTP API and a small web page to watch downloads.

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

A link is a Spotify playlist, album or track, or a public ListenBrainz playlist such as a weekly recommendation, in the form `https://listenbrainz.org/playlist/<id>`. ListenBrainz needs no account. To fetch one song by name, `search` lists the downloadable recordings and `--get N` downloads the one you pick. dredge never picks for you. A picked track goes to `Singles/`, as MusicGrabber files it. dredge reads the track's release from Monochrome to tag the album, album artist, date, disc and track number, so Navidrome groups the track with its album. If that lookup fails, dredge still downloads the track with the basic tags. `get` never overwrites a file and skips what the library already has, so rerunning it resumes. Ctrl-C stops the run and leaves no partial files.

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
| `DB_PATH` | per-user config dir | index database; the image sets `/data/dredge.db` |

## The library

dredge fits a library that MusicGrabber, Lidarr and Navidrome already share.

- Playlist and single tracks go to `Singles/Artist/Title.flac`, as MusicGrabber files them.
- Albums go to `Artist/Album/01 Title.flac`.
- A Spotify playlist also gets `Singles/<name> (Spotify <id>).m3u` with relative paths, which Navidrome imports. Rerunning updates it. A ListenBrainz playlist gets no file. dredge files its tracks as singles.
- `scan` reads FLAC, MP3, M4A and Ogg tags into a SQLite index of ISRC, title and artists. It indexes Opus files and untagged files under `Singles/` from their path. It skips hidden folders.
- A track counts as already there when an ISRC matches, or the title and an artist match. Live and remix versions count as different tracks.

dredge writes files 0644 in 0755 folders. Run it as the user that owns the library, which is uid 1000 on Altair. `get` refuses to run if the music dir does not exist, so it never fills an unmounted volume.

## Server and API

`dredge serve` queues links and works through them in the background, one job at a time with `WORKERS` tracks in parallel. It keeps progress in the database, so a restart picks up where it stopped. The web page at `/` takes a Spotify or ListenBrainz link or a song name. For a song name it lists results to pick from. The page lists running jobs and history. Click a job to see what is downloading, what is still to do and what finished.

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
| `GET /api/recs` | the recommendation status: users with their current playlists, counts of files not yet kept, kept and in the trash, and `due`, the files removed next |
| `POST /api/recs/check` | ask ListenBrainz now, then sync and expire; 202 |
| `GET /api/recs/settings` | recommendation users and settings, and `ready`, which names the missing setting and is empty when none is missing |
| `PUT /api/recs/settings` | `{"grace_days", "dry_run", "check_interval"}` |
| `POST /api/recs/users` | `{"navidrome_user", "navidrome_password", "listenbrainz_user", "follow"}`; 201, or 400 when Navidrome refuses the login or ListenBrainz does not know the user |
| `PUT /api/recs/users/{id}` | the same; an empty password keeps the stored one |
| `DELETE /api/recs/users/{id}` | forget a user; their Navidrome playlist is left alone |
| `GET /health` | liveness |

Job statuses are `queued`, `resolving`, `running`, `done`, `partial`, `failed` and `cancelled`. A `partial` job finished, but a track failed, so retry it. A `failed` job could not fetch its link. Track statuses are `pending`, `downloading`, `done`, `have`, `duplicate`, `not_stocked`, `lossy_only`, `no_match`, `ambiguous` and `failed`. `lossy_only` means Monochrome only has the track as AAC. A `done` job can still hold tracks that were not fetched, such as `no_match`. The counts say how many.

Tracks from a link that end `no_match` or `not_stocked` go on a wanted list, which the web page shows. You can add a song that search did not find by title and artist, below the results. dredge looks the song up in Deezer's public catalogue for its exact title, length and ISRC, and later takes the recording with that ISRC. If Deezer has no single match, dredge keeps the song as typed. The song then stays wanted as `ambiguous` if the catalogue later has several versions. `serve` looks for wanted tracks again every `DREDGE_WANT_INTERVAL`. It queues a track the catalogue now has as a picked track, drops a track the library now has, and leaves the rest for the next look. dredge does not put `lossy_only` tracks on the list, because search lists them and every look would fetch the same AAC.

A job or wanted track with `"origin": "recommendation"` exists for a recommendation playlist, and nobody asked for it directly. The Recommendations section below explains them. dredge records which files such a job downloaded and which tracks the playlist has. It records them too when a track arrives later from the wanted list or Soulseek. Once a link, a picked track or `dredge get` finds one of those files, the file counts as asked for. dredge never counts a file the library already had as a recommendation's file.

With the three `DREDGE_SLSKD_` settings, dredge looks on Soulseek, through [slskd](https://github.com/slskd/slskd), for a wanted track the catalogue still lacks. Each search is a job of its own. dredge only searches for a track with a known length, and ListenBrainz does not know the length of every track. A FLAC qualifies when its length is within 5s, its file name is the title and an artist is in its path. When slskd reports the format, it must be 16 or 24 bit at 44.1kHz or more. dredge asks up to three users, those with a free slot first. It checks the file's real length, tags the file from the wanted entry and files it as a single, then removes slskd's copy. dredge must be able to read and delete files in `DREDGE_SLSKD_DIR`. Soulseek files carry no ISRC, so a file converted from a lossy one can still pass.

With `DREDGE_API_KEY` set, send `X-Api-Key` on `/api` calls. The web page asks for the key once. `/health` and the page itself stay open. Without a key every `/api` route is open, so keep dredge behind your own auth or on a private network. `serve` refuses to start if the music dir does not exist.

## Recommendations

With `DREDGE_NAVIDROME_URL`, `DREDGE_SECRET_KEY` and `DREDGE_API_KEY` set, the recommendations page takes Navidrome users. The web page links to it at the top. Each user has a Navidrome username and password, a ListenBrainz username and the playlist types to follow. The types are `weekly-exploration`, `weekly-jams` and `daily-jams`. Before it saves a user, dredge logs in to Navidrome and looks the listener up on ListenBrainz, so it refuses a typo. dredge stores the password encrypted and no API returns it. Without `DREDGE_API_KEY` dredge saves no users, because anyone could then change them.

Every `check_interval`, dredge asks ListenBrainz for the playlists it made for each user and takes the newest of every followed type. The interval is 6h unless you change it on the page. dredge queues a new playlist as a job of its own, like a pasted link. The new playlist replaces the previous one as the user's current playlist. If the job for a current playlist ended with failed tracks, the next check runs that job again.

For each user and type, dredge keeps one public Navidrome playlist, owned by that user and named like `Weekly Exploration (barend)`. Every five minutes dredge sets the playlist to the tracks of the current recommendation that Navidrome has indexed. A track that arrives later from the wanted list joins the playlist on a later round. Starting a Navidrome scan needs an admin, so a new file shows up only after Navidrome's own scan. dredge finds the playlist again by its id, so you can rename it in Navidrome. dredge and Navidrome must see the library under the same root folder.

dredge keeps a recommended file only when someone wants it. At every check of ListenBrainz, dredge also removes the recommended files nobody kept. It removes a file only when all of these are true:

- dredge downloaded it for a recommendation, and the library did not have it before.
- No link, picked track or `dredge get` has found it since.
- No configured user has starred it in Navidrome.
- It is in no user's current playlist, and has not been for `grace_days`, which is 14 unless changed.
- It is still the file dredge wrote, judged by its size.
- Navidrome has it indexed under the same path. dredge matches a star by path, so if Navidrome sees the library under another folder, dredge removes nothing and `unindexed` in `GET /api/recs` counts the files it left alone.

dredge stops tracking a file that someone moved, renamed or replaced, and never touches it. If dredge cannot read one user's stars, it removes nothing in that round. To remove a file, dredge moves it to `.dredge-trash/` under the library root, which Navidrome and dredge both skip. A week later dredge deletes the file from there. To get a file back within that week, move it out of the trash by hand. `dry_run` is on until you switch it off on the page. While it is on, dredge only logs what it would remove.

## How it works

1. For Spotify, dredge takes an anonymous token from the embed page, then reads playlists, albums and tracks of any length from the web player's GraphQL API. For ListenBrainz, dredge uses the public API, which gives each track's title, artists, album and usually its length.
2. dredge searches Monochrome by artist and title. The results carry the ISRC and list only downloadable tracks. A match needs the same title, a shared artist and a length within 5s.
3. dredge streams the FLAC through a tagger into a temp file, then renames the file into place. The tagger writes title, artists, album, album artist, track, disc, date, ISRC and cover. dredge retries transient failures. When Monochrome answers HTTP 429, all downloads pause before they try again, for 30s at first and for at most 5 minutes.

Monochrome serves whatever quality it has, often 24-bit, so tracks are 25 to 95 MB.

## Development

Development needs [just](https://github.com/casey/just), Go and [golangci-lint](https://golangci-lint.run/). Only the `web/` build needs Node 24.

```sh
just setup          # once: point git at the repo hooks
just check          # gofmt, lint and tests, as CI and the pre-commit hook run them
just live           # smoke-test the real Spotify, ListenBrainz and Monochrome over the network
just build          # builds web/ then the binary
```

`just live` also syncs a playlist to a test Navidrome when `DREDGE_TEST_NAVIDROME_URL`, `_USER`, `_PASSWORD` and `_PATHS` are set. `_PATHS` holds two library paths that server has indexed, separated by a comma. Use a throwaway server, because the sync creates a playlist there.

Commits follow [conventional commits](https://www.conventionalcommits.org/), and the hooks enforce them. After CI passes on `main`, the release workflow tags the next version with `svu` and publishes binaries and `ghcr.io/jigsmiths/dredge` with GoReleaser.

## License

MIT
