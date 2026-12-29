# Reference

The [README](../README.md) covers installing and running dredge. This page holds the details.

## The library

dredge uses a layout that Navidrome, Lidarr and similar tools understand, so it can share a library with them.

- Playlist and single tracks go to `Singles/Artist/Title.flac`.
- Albums go to `Artist/Album/01 Title.flac`.
- A Spotify playlist also gets `Singles/<name> (Spotify <id>).m3u` with relative paths, which Navidrome imports. Rerunning updates it, and so does a wanted track from the playlist that is found later. A ListenBrainz playlist gets no file. dredge files its tracks as singles.
- `scan` reads FLAC, MP3, M4A and Ogg tags into a SQLite index of ISRC, title and artists. It indexes Opus files and untagged files under `Singles/` from their path. It skips hidden folders.
- A track counts as already there when an ISRC matches, or the title and an artist match. Live and remix versions count as different tracks.

dredge writes files 0644 in 0755 folders. `get` and `serve` refuse to run if the music dir does not exist, so dredge never fills an unmounted volume.

A picked track from `search` goes to `Singles/`. dredge reads the track's release from Monochrome to tag the album, album artist, date, disc and track number, so Navidrome groups the track with its album. If that lookup fails, dredge still downloads the track with the basic tags.

## API

With `DREDGE_API_KEY` set, send `X-Api-Key` on `/api` calls. `/health` and the web page itself stay open.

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
| `POST /api/wanted/{id}/check` | look for one wanted track now, ahead of the others waiting for Soulseek; 202 |
| `GET /api/wanted/settings` | `scheduled`, whether wanted tracks are looked for again on their own, and `check_interval`, how often |
| `PUT /api/wanted/settings` | `{"scheduled", "check_interval"}`; the interval is at least `5m` |
| `DELETE /api/wanted/{id}` | stop looking for a track |
| `POST /api/scan` | re-index the library |
| `GET /api/recs` | the recommendation status: users with their current playlists, counts of files not yet kept, kept and in the trash, and `due`, the files removed next |
| `POST /api/recs/check` | ask ListenBrainz now, then sync and expire; 202 |
| `GET /api/recs/settings` | recommendation users and settings, and `ready`, which names the missing setting and is empty when none is missing |
| `PUT /api/recs/settings` | `{"grace_days", "dry_run", "check_interval"}` |
| `POST /api/recs/users` | `{"navidrome_user", "navidrome_password", "listenbrainz_user", "follow"}`; 201, or 400 when Navidrome refuses the login or ListenBrainz does not know the user |
| `PUT /api/recs/users/{id}` | the same; an empty password keeps the stored one |
| `DELETE /api/recs/users/{id}` | forget a user; their Navidrome playlist is left alone |
| `POST /api/recs/users/{id}/rebuild/{type}` | build that user's playlist of that type again now; 202, or 404 when the user does not follow the type |
| `GET /health` | liveness |

`dredge serve` runs up to `JOBS` jobs at once, each with `WORKERS` tracks in parallel. A rate limit from Monochrome pauses all of them. It keeps progress in the database, so a restart picks up where it stopped.

`GET /api/jobs/{id}` includes the job's log as `events`; pass `?since=<seq>` for only the newer lines. The log is kept in memory, so a restart clears it. `GET /api/jobs` gives each running job an `activity` with its tracks downloading and latest log lines.

Job statuses are `queued`, `resolving`, `running`, `done`, `partial`, `failed` and `cancelled`. A `partial` job finished, but a track failed, so retry it. A `failed` job could not fetch its link. Track statuses are `pending`, `downloading`, `done`, `have`, `duplicate`, `not_stocked`, `lossy_only`, `no_match`, `ambiguous` and `failed`. `lossy_only` means Monochrome only has the track as AAC. A `done` job can still hold tracks that were not fetched, such as `no_match`. The counts say how many.

A job or wanted track with `"origin": "recommendation"` exists for a recommendation playlist, and nobody asked for it directly.

## The wanted list

Tracks from a link that end `no_match` or `not_stocked` go on a wanted list, which the web page shows. You can add a song that search did not find by title and artist, below the results. dredge looks the song up for its exact title, length and ISRC, and later takes the recording with that ISRC. With `DREDGE_LISTENBRAINZ_TOKEN` set, ListenBrainz finds the recording and MusicBrainz gives its details. dredge drops that answer when the title or artist differs from yours, or when it is a live or other version you did not ask for. It then asks Deezer's public catalogue, as it does without the token. If Deezer has no single match either, dredge keeps the song as typed. The song then stays wanted as `ambiguous` if the catalogue later has several versions.

`serve` looks for wanted tracks again at the interval set on the settings page, or only on request when the schedule is switched off there. Until they are saved, `DREDGE_WANT_INTERVAL` sets both, with `0` for off. It queues a track the catalogue now has as a picked track, drops a track the library now has, and leaves the rest for the next look. A queued track stays on the list until it is downloaded, so one whose download fails is looked for again. A `lossy_only` track goes on the list too, but dredge looks for it only on Soulseek, because the catalogue would serve the same AAC again.

While the schedule is on, a recommendation playlist does not search the catalogue for a track that is already wanted and was looked for within the interval. The job lists it as `no_match` with the reason "already wanted". A link you paste always searches.

A track only a recommendation playlist asked for leaves the wanted list once no user's current playlist still waits for it: when a new playlist replaces that one, or its user is removed or stops following the type. A track you asked for yourself stays.

## Soulseek

With the three `DREDGE_SLSKD_` settings, dredge looks on Soulseek, through [slskd](https://github.com/slskd/slskd), for a wanted track the catalogue still lacks. Each search is a job of its own. dredge only searches for a track with a known length, and ListenBrainz does not know the length of every track.

A FLAC qualifies when its length is within 5s, its file name is the title and an artist is in its path. When slskd reports the format, it must be 16 or 24 bit at 44.1kHz or more. When no FLAC qualifies, an MP3 does on the same terms if slskd reports 320 kbps, or 220 kbps or more for a variable bitrate file (V0). Any FLAC is asked for before any MP3. dredge asks up to three users, those with a free slot first, and moves on to the next if a download has not started after 10 minutes, or 2 minutes for an MP3. It checks the file's real length, tags the file from the wanted entry and files it as a single (`.flac` or `.mp3`), then removes slskd's copy. A track filed as an MP3 stays wanted, as "have an MP3, looking for a FLAC". Each wanted check searches Soulseek for a FLAC only. When one turns up, dredge files it, moves the MP3 to `.dredge-trash` instead of deleting it, and points the playlists and the playlist file at the FLAC. dredge must be able to read and delete files in `DREDGE_SLSKD_DIR`. Soulseek files carry no ISRC, so a file converted from a lossy one can still pass.

## Recommendations

Each user on the recommendations page has a Navidrome username and password, a ListenBrainz username and the playlist types to follow. The types are `weekly-discovery` and `release-radar`, and dredge makes both from the user's listens. Before it saves a user, dredge logs in to Navidrome and looks the listener up on ListenBrainz, so it refuses a typo. dredge stores the password encrypted and no API returns it. Without `DREDGE_API_KEY` dredge saves no users, because anyone could then change them.

Every `check_interval`, dredge looks at each user's followed types and makes a new playlist for any that is due. The interval is 6h unless you change it on the settings page. dredge queues a new playlist as a job of its own, like a pasted link. The new playlist replaces the previous one as the user's current playlist. If the job for a current playlist ended with failed tracks, the next check runs that job again.

Rebuild on the recommendations page builds one user's playlist of one type again without waiting for the next week. The new playlist never repeats a track of an earlier one, so the tracks it replaces leave the playlist and expire as described below. If dredge finds nothing new, the playlist stays as it is. The name of a rebuilt playlist ends with the day and UTC time of the rebuild. The next playlist still comes on Monday.

For each user and type, dredge keeps one public Navidrome playlist, owned by that user and named like `Weekly Discovery (alice)`. Every five minutes dredge sets the playlist to the tracks of the current recommendation that Navidrome has indexed. A track that arrives later from the wanted list joins the playlist on a later round. Starting a Navidrome scan needs an admin, so a new file shows up only after Navidrome's own scan. dredge finds the playlist again by its id, so you can rename it in Navidrome.

dredge deletes a Navidrome playlist it made when its user is removed, gets another Navidrome username or stops following the type. It deletes by that id, so a playlist you made yourself stays. If Navidrome refuses or cannot be reached while a user is removed or renamed, the playlist stays and the log says so. The tracks are not deleted with the playlist: they expire as described below.

### Weekly Discovery

The first check of each week builds a user's new `weekly-discovery` playlist. A week starts on Monday at 00:00 UTC, whatever day the last playlist was made:

1. It reads the user's ListenBrainz listens of the last 90 days and takes the 10 artists they played most in the last 30.
2. It asks ListenBrainz for artists similar to each of those, in turn, and leaves out every artist the user played in the last 90 days. Artists in the user's mixes of the last 4 weeks come last.
3. With `DREDGE_LISTENBRAINZ_TOKEN` set, ListenBrainz gives each artist's most played tracks. Without it, dredge takes them from the Deezer page that MusicBrainz links for the artist. dredge never matches an artist by name. dredge picks one of the five most played, more often a better known one. It skips live, remix and other versions, songs the library already has and songs it suggested to the user before.
4. It stops at 50 tracks, and queues the playlist like a pasted ListenBrainz one.

The picks are the same all week for a user, so a second check that week changes nothing. dredge looks up one artist at a time, so building a playlist takes a few minutes.

### Release Radar

The first check of each week, from Monday at 00:00 UTC, builds a user's new `release-radar` playlist, and needs no key for it:

1. It asks ListenBrainz for everything that came out in the last 30 days, once for all users, and keeps the releases by artists the user played in the last 90 days.
2. It adds the releases by artists similar to the 25 the user played most, taking each of those 25 in turn, and never an artist the user already played.
3. It keeps albums, EPs and singles, and leaves out compilations, live sets, remixes, soundtracks and other versions. The releases of the artists the user plays most come first, and those of similar artists last.
4. MusicBrainz gives each release's tracks with their ISRCs. From an album or EP dredge takes the track played most on Deezer, found by ISRC, so no track is matched by name. If Deezer returns an error, dredge goes through the tracks in the release's own order. After a timeout it does so for 10 minutes without asking Deezer. It skips songs the library already has and songs it suggested to the user before.
5. It takes at most two releases of a played artist and one of a similar artist, and stops at 50 tracks or 80 releases.

When nothing new is out, the previous playlist stays the current one.

### What dredge removes

dredge records which files a recommendation job downloaded, also when a track arrives later from the wanted list or Soulseek. Once a link, a picked track or `dredge get` finds one of those files, the file counts as asked for. dredge never counts a file the library already had as a recommendation's file.

At every check of ListenBrainz, dredge removes the recommended files nobody kept. It removes a file only when all of these are true:

- dredge downloaded it for a recommendation, and the library did not have it before.
- No link, picked track or `dredge get` has found it since.
- No configured user has starred the track itself in Navidrome. A star on its album or artist, a rating, a place in someone's own playlist, and a star from a Navidrome user who is not set up in dredge do not keep it.
- It is in no user's current playlist, and has not been for `grace_days`, which is 14 unless changed. The playlist of a type a user no longer follows is not current.
- It is still the file dredge wrote, judged by its size.
- Navidrome has it indexed under the same path. dredge matches a star by path, so if Navidrome sees the library under another folder, dredge removes nothing and `unindexed` in `GET /api/recs` counts the files it left alone.

dredge stops tracking a file that someone moved, renamed or replaced, and never touches it. If dredge cannot read one user's stars, it removes nothing in that round. To remove a file, dredge moves it to `.dredge-trash/` under the library root, which Navidrome and dredge both skip. A week later dredge deletes the file from there. To get a file back within that week, move it out of the trash by hand. While `dry_run` is on, dredge only logs what it would remove.

## How it works

1. For Spotify, dredge takes an anonymous token from the embed page, then reads playlists, albums and tracks of any length from the web player's GraphQL API. For ListenBrainz, dredge uses the public API, which gives each track's title, artists, album and usually its length.
2. dredge searches Monochrome by artist and title. The results carry the ISRC and list only downloadable tracks. A match needs the same title, a shared artist and a length within 5s.
3. dredge streams the FLAC through a tagger into a temp file, then renames the file into place. The tagger writes title, artists, album, album artist, track, disc, date, ISRC and cover. dredge retries transient failures. When Monochrome answers HTTP 429, all downloads pause before they try again, for 30s at first and for at most 5 minutes.

Monochrome serves whatever quality it has, often 24-bit, so tracks are 25 to 95 MB.

## Development

`just live` smoke-tests the real Spotify, ListenBrainz and Monochrome over the network. It also syncs a playlist to a test Navidrome when `DREDGE_TEST_NAVIDROME_URL`, `_USER`, `_PASSWORD` and `_PATHS` are set. `_PATHS` holds two library paths that server has indexed, separated by a comma. Use a throwaway server, because the sync creates a playlist there.

Commits follow [conventional commits](https://www.conventionalcommits.org/), and the hooks enforce them. Merging to `main` does not release. `just release`, or running the Release workflow by hand, tags one version for everything merged since the last tag with `svu` and publishes binaries and `ghcr.io/jigsmiths/dredge` with GoReleaser. Merge a batch and release once, or release a single fix straight after merging it. Only `feat:`, `fix:` and breaking changes call for a version, so `ci:`, `build:` and `chore:` commits wait for the next one. `just release force` tags a patch for them anyway, and `just release republish` publishes the latest tag again after a failed release. A release with nothing merged since the last tag does nothing.
