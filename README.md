# Fidelity

A [HolyArrs](https://holyarrs.com) plugin that scores every movie and TV show file in your library out of 100, so you can decide what to upgrade next. It shows up in three places:

- a **Fidelity** page, opened from the plugin's card on the Plugins page, with the lowest scores first. A **Movies / TV shows** switch left of the search bar changes the list; a show is one line, with its number of episodes and the average score of its episodes. Click it to open its seasons, each with its own score, and click a season to open its episodes. Click a movie or an episode to open its page in the library (an episode opens its show, which has no page of its own for it),
- a **card on Home**: the library average as a figure like the Home tiles, which opens the page, and under it the date and time of the last scan. The average is the one of every file, movies and episodes together: a movie counts for one and an episode counts for one, so a long show weighs what its episodes weigh,
- a **card on each movie page**: its score and what holds it back.

![The Fidelity page in HolyArrs: search and filters, then the movies with the lowest scores first and what holds each score back](docs/screenshot.png)

## What the score means

The score looks at the file itself, not the release label:

- the video bitrate (total bitrate minus the audio), weighted by the codec (HEVC and AV1 count for more than H.264, and a 10-bit encode counts for 10% more than 8-bit),
- the resolution (1080p and 4K have different reference bitrates), and the images a second: the reference rises in proportion above 24 (at most ×2.5, at 60), since a file at 60 needs more bits for the same picture,
- the age of the film (older films need less bitrate to look good),
- the audio codec and channels.

It is 85% video and 15% audio. A file that is still downloading is never scored: a movie that has only a download is not listed, and one that has a file keeps the score of that file. A file HolyArrs has not read yet is left out until it has. A scan that misses titles (a request failed) never replaces a complete one: the page keeps showing that one, and a new scan follows two minutes later. HolyArrs allows a plugin 600 calls a minute, so a scan reads its first 100 titles at once and 7 a second after that (about 2 minutes for 900 shows). A TV show's score is the average of its episode files, and a season's score is the average of its own episodes; its resolution and codecs are the ones most of its episodes have, and what holds it back is what holds back the most episodes. A file that holds two episodes (S01E01E02) counts once: each episode gets half of its size, so its bitrate and score are those of a normal episode.

The page does not carry finished rows, so it stays small with a big library (30,000 movies make a page of about 3 MB; HolyArrs reads at most 20 MB of a plugin's answer). It carries each movie as a small record and each show with its seasons, and builds the table as you scroll, 100 rows at a time. Opening the page scans again when the last scan is older than 15 minutes (whatever the size of the library). The round arrow next to the info button scans again right away, whatever the age of the last scan. Every scan, from whoever it comes, starts the 15 minutes and the six hours between two scans nobody asked for again, and the Home card follows it; HolyArrs lets a page reload for about ten minutes after it opened, after which you open it again. Sorting, the filters and the search work on the whole library, not only on the rows already drawn. The episodes of a season are read from HolyArrs, through the page bridge, the first time the season opens. The score of a movie or an episode is then calculated in the page (`score.js`), the same way as in `score.go`; a test keeps the two the same (it needs Node, and is skipped without).

## What holds a score back

The card on a movie page names the one thing that would lift the score most, without changing the score:

- **its bitrate**: the video is starved for its resolution and codec, with the bitrate that would score 90 on the video,
- **its audio**: a lossy track is the weak spot, with the points a lossless one would add,
- **its resolution**: a 1080p file tops out at 95, and only a 4K file can score higher,
- or nothing, when the file is already close to the best the film can score.

## Permissions

| Permission | Why |
|---|---|
| `pages.add` | Adds the Fidelity page, which opens from the plugin's card on the Plugins page |
| `pages.home-widget` | Shows the card on Home |
| `pages.title-section` | Shows the card on each movie page. HolyArrs tells the plugin which movie page is open, and the install screen says so |
| `library.read` | Reads your movies, shows and their files. A season's episodes are read when you open it |

The plugin only reads. It calls no outside website.

## Settings

Two switches, both on by default, in the plugin's settings on the Plugins page: **Card on Home** and **Card on each movie page**. Turn one off to hide that card. Saving restarts the plugin, and a Home card shown earlier can stay until it does.

Needs HolyArrs 1.4.1 or newer: it draws a card row as a figure (1.3.19), lets a plugin page fill the window under the top bar (1.3.28), and lets a plugin page open a HolyArrs page, the library page of a movie or an episode (1.4.0). The page also suggests its place in the sidebar, under Statistics, which a HolyArrs before 1.4.1 refuses (the page would not show at all).

## Develop

```sh
go vet ./...
go test ./...
```

To try the plugin in a HolyArrs in developer mode, build it (`GOARCH=arm64 ./build-dev.sh` for an ARM server) and copy the two files in `build/fidelity/` to `<config folder>/plugins/_dev/fidelity/`. The script puts the icon in the copied manifest, because developer mode does not turn `icon_file` into an icon the way the release tools do.

To preview the page with your real library, point it at your HolyArrs and give it an API key through the environment (never write the key in a file):

```sh
HOLYARRS_PLUGIN_TARGET=https://your-holyarrs HOLYARRS_DEV_API_KEY=... go run . -render /tmp/fidelity.html
```

## Licence

MIT
