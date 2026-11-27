# Fidelity

A [HolyArrs](https://holyarrs.com) plugin that adds a **Fidelity** page. It scores every movie file in your library out of 100 and lists the lowest scores first, so you can decide which movies to upgrade next.

![The Fidelity page in HolyArrs, listing the lowest-scoring movies first](docs/screenshot.webp)

## What the score means

The score looks at the file itself, not the release label:

- the video bitrate (total bitrate minus the audio), weighted by the codec (HEVC and AV1 count for more than H.264),
- the resolution (1080p and 4K have different reference bitrates),
- the age of the film (older films need less bitrate to look good),
- the audio codec and channels.

It is 85% video and 15% audio. A file still downloading is scored from its release name.

## Permissions

| Permission | Why |
|---|---|
| `pages.add` | Adds the Fidelity page under Plugins |
| `library.read` | Reads your movies and their files |
| `downloads.read` | Scores files that are still downloading |

The plugin only reads. It calls no outside website and has no settings.

## Develop

```sh
go vet ./...
go test ./...
```

To preview the page with your real library, point it at your HolyArrs and give it an API key through the environment (never write the key in a file):

```sh
HOLYARRS_PLUGIN_TARGET=https://your-holyarrs HOLYARRS_DEV_API_KEY=... go run . -render /tmp/fidelity.html
```

## Licence

MIT
