# Spool

A free Windows app that renames TV shows, movies and music so Plex can read them.

![Spool showing new names for a season of a show](docs/spool.png)

Spool is new, so try it on a few files first. You can undo a rename from the History tab.

## What it does

- Matches files to episode lists and shows every new name before it changes anything.
- Renames season folders, and moves episodes that are in the wrong season's folder.
- Handles anime numbered straight through, such as 019 in a Season 2 folder.
- Renames captions and `.nfo` files along with their episode.
- Compares two copies of an episode, keeps the better one, and moves the other to a folder you choose. It doesn't delete videos or replace existing files.
- Downloads YouTube videos you have the right to download, and numbers them for Plex.

## See it in action

### Keeps the better copy

When you have an episode twice, Spool checks the picture, length and sound. It keeps the better one and tells you why. You can always pick the other.

![Two copies of an episode compared, with the 1080p one kept over a bigger 720p file](docs/duplicates.png)

### Sorts movies into their own folders

![Four messy movie file names turned into tidy names, each in its own folder](docs/movies.png)

### Undoes any rename

Every rename is saved in History, so you can put files back later.

![The History tab with one rename ticked and ready to undo](docs/history.png)

### Numbers YouTube shows by season

Turn a channel's playlists into seasons that Plex can read. Only download videos you made or have permission to download.

![A channel's Season 1 playlist with each video given an episode number](docs/youtube.png)

The shows, movies and channel in these pictures are made up.

## Get started

1. Download `Spool.zip` from the [Releases page](https://github.com/NerdysMods/spool/releases), unzip it, and put `Spool.exe` in its own folder.
2. Open `Spool.exe`. There's nothing to install. Windows may warn you that the publisher is unknown, because the app isn't signed.
3. Paste or browse to a folder of videos, check the new names, and click **Rename**.

It opens in its own window using Edge or Chrome.

When a new version is out, Spool shows a bar at the top. Click **Update** and it downloads the new version from this page, checks it, and restarts. It looks when it opens and then once a day, and you can turn that off in Settings.

## Get your own keys

TV shows work without any keys, using TVmaze. For more sources, sign up with the sites you want and paste each key under **Settings > Name sources**. Spool doesn't come with any keys. Yours stay on your computer and are only sent to the site they belong to.

| Site | Used for | Where to get a key |
| --- | --- | --- |
| TheMovieDB | Movies and shows | [Account settings, API](https://www.themoviedb.org/settings/api) |
| TheTVDB | Shows | [API signup](https://thetvdb.com/api-information/signup). Add the PIN too if your key came with one |
| OMDb | Movies TheMovieDB doesn't have | [Key request](https://www.omdbapi.com/apikey.aspx), sent by email |
| AcoustID | Naming songs by their sound | An [app key](https://acoustid.org/new-application) and a [user key](https://acoustid.org/api-key) |
| AniDB | Anime | [Register a client](https://anidb.net/software/add) with version 1, then enter its name |

Start with TheMovieDB, since it covers both movies and shows. Each site has its own rules, and several are free for personal use only. Never post your keys or your `settings.json` file, including in bug reports.

## YouTube

Only download videos you made or have permission to download. YouTube's terms don't allow downloading other videos. You're responsible for what you download.

Spool doesn't include a downloader. If you turn this part on, it gets [yt-dlp](https://github.com/yt-dlp/yt-dlp), [Deno](https://github.com/denoland/deno) and [FFmpeg](https://github.com/yt-dlp/FFmpeg-Builds) from their own GitHub pages. Each has its own license.

## Build it yourself

You need Go 1.27, on any system:

    GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-s -w -H=windowsgui" -o Spool.exe .

Run the tests with `go test ./...`. [How the code is laid out](docs/CODE.md) says what each file does.

## Credits

Episode data comes from [TVmaze](https://www.tvmaze.com), licensed CC BY-SA 4.0, and from [TheTVDB](https://thetvdb.com). Movie and episode data comes from [TMDB](https://www.themoviedb.org). This product uses the TMDB API but is not endorsed or certified by TMDB. Anime data comes from [AniDB](https://anidb.net), song matches from [AcoustID](https://acoustid.org), and some movie data from [OMDb](https://www.omdbapi.com).

Spool isn't connected to Plex, FileBot, YouTube or any of these sites.

## License

[MIT](LICENSE)
