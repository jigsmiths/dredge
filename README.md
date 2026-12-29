# dredge

[![ci](https://github.com/jigsmiths/dredge/actions/workflows/ci.yml/badge.svg)](https://github.com/jigsmiths/dredge/actions/workflows/ci.yml)
[![coverage](https://codecov.io/gh/jigsmiths/dredge/graph/badge.svg)](https://codecov.io/gh/jigsmiths/dredge)

dredge downloads singles, albums and Spotify or ListenBrainz playlists as tagged FLAC into a music library, without a browser. It is a Go CLI and a server with a job queue, an HTTP API and a small web page.

- Skips what the library already has and never overwrites a file.
- Keeps a wanted list for tracks the catalogue lacks, and can look for them on Soulseek through [slskd](https://github.com/slskd/slskd).
- Makes each Navidrome user a weekly playlist of new music from their ListenBrainz listens, and removes the tracks nobody kept.

Spotify and Monochrome are unofficial APIs and can change without notice.

## Install

```sh
docker run -d -p 8080:8080 \
  -v /path/to/music:/music -v dredge-data:/data \
  -e DREDGE_API_KEY=change-me \
  ghcr.io/jigsmiths/dredge
```

Open `http://localhost:8080` and paste a link or type a song name. The container runs as uid 1000, which must own the music folder. Binaries are on the [releases page](https://github.com/jigsmiths/dredge/releases).

The CLI does the same without the server:

```sh
dredge get <link>                       # download a playlist, album or track
dredge search heart barracuda --get 2   # find a song by name and download result 2
dredge serve                            # API and web page on :8080
```

Run `dredge` with no command to see every command and flag.

## Settings

| Env | Default | |
|---|---|---|
| `MUSIC_DIR` | `/music` | library root |
| `DB_PATH` | per-user config dir | index database; the image sets `/data/dredge.db` |
| `PORT` | `8080` | `serve` listen port |
| `WORKERS` | `4` | parallel lookups and downloads per job |
| `JOBS` | `2` | jobs `serve` runs at once |
| `DREDGE_API_KEY` | unset | when set, `/api` needs it in an `X-Api-Key` header |
| `DREDGE_SINGLES_DIR` | `Singles` | singles folder under the root; `-` for none |
| `DREDGE_WANT_INTERVAL` | `24h` | how often `serve` looks for wanted tracks again, until set on the settings page; `0` for only on request |
| `DREDGE_SLSKD_URL`, `_API_KEY`, `_DIR` | unset | slskd address, API key and downloads folder, for Soulseek |
| `DREDGE_SOULSEEK_QUEUE` | `10` | Soulseek jobs queued at once; a wanted check queues the next as one finishes |
| `DREDGE_NAVIDROME_URL` | unset | Navidrome address, for recommendations |
| `DREDGE_SECRET_KEY` | unset | any long random text; encrypts the stored Navidrome passwords |
| `DREDGE_GENIUS_TOKEN` | unset | Genius client access token, for searching by lyrics |
| `DREDGE_LISTENBRAINZ_TOKEN` | unset | any ListenBrainz user token; Weekly Discovery then uses ListenBrainz, not Deezer, and songs added by name try it first |
| `PYROSCOPE_SERVER_ADDRESS` | unset | send profiles from `serve` to Pyroscope |

Without `DREDGE_API_KEY` every `/api` route is open, so keep dredge on a private network.

## Recommendations

Set `DREDGE_NAVIDROME_URL`, `DREDGE_SECRET_KEY` and `DREDGE_API_KEY`, then open "recommendations" on the web page. Add each Navidrome user with their password and ListenBrainz username. dredge and Navidrome must see the library under the same root folder.

dredge downloads each user's newest playlist and keeps a public Navidrome playlist such as `Weekly Discovery (alice)`. Star a track in Navidrome to keep it. Only a star on the track itself counts, not one on its album or artist, a rating or a place in your own playlist. dredge only logs what it would remove until you switch off dry run on the settings page.

The [reference](docs/reference.md) has the API, the library layout and the removal rules.

## Build from source

You need Go, Node and [just](https://github.com/casey/just).

```sh
just setup     # once: use the repo's git hooks
just check     # what CI runs: format, lint, tests
just build     # build web/ and the binary
```

## License

MIT
