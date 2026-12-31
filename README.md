# Spool

A free Windows app that renames TV shows, movies and music so Plex can read them.

![Spool showing new names for a season of a show](docs/spool.png)

Spool is new, so try it on a few files first. You can undo a rename from the History tab.

## What it does

- Matches files to episode lists and shows every new name before it changes anything.
- Renames show and season folders, and moves episodes that are in the wrong season's folder.
- Gives each movie its own folder and puts the quality in its name.
- Finds the new files in your library each time it opens.
- Puts everything where it belongs: episodes with their show, movies with movies.
- Renames subtitles and `.nfo` files along with their episode or movie.
- Handles anime numbered straight through, such as 019 in a Season 2 folder.
- Compares two copies of an episode, keeps the better one, and moves the other to a folder you choose. It doesn't delete videos or replace existing files.
- Downloads YouTube videos you have the right to download, and numbers them for Plex.

## New in 2.1

### Attach your library

Pick your shows and movies folders once. Each time Spool opens, it looks there and lists only the files you've added since. What's already there counts as done.

![Eight new files found in a library, grouped under three shows and movies](docs/library.png)

### Organize it all

**Organize my library** goes through everything you have and lists what has the wrong name or is in the wrong folder. Look it over, then one click fixes it all, and Undo puts it back.

![Movies found in the TV folder, about to move to the movies folder with the right names](docs/organize.png)

<details>
<summary><b>Movies and shows go to the right library</b></summary>

- A movie in your shows folder moves to your movies folder, and a show in your movies folder moves to your shows folder. Trailers and subtitles go along.
- Spool only moves a movie when a movie site has it with the same year, and a show when its files say which episode they are.
- A movie inside a show's own folder stays with the show.
- In Settings, each of your folders is for Shows, Movies or Mixed. Nothing leaves a Mixed folder.

</details>

<details>
<summary><b>Loose episodes go into their show's folder</b></summary>

An episode outside its show's folder moves into the right season, with its subtitles. A new show gets its own folder. The folder it was downloaded in goes away if only small files are left in it, and Undo brings it back. You can turn this off in Settings.

![Two episodes and a subtitle about to move into a show's season 2 folder](docs/filed.png)

</details>

<details>
<summary><b>Files still downloading are left alone</b></summary>

Spool leaves a file alone if it's still being written, has a download program's `.part` file beside it, or has parts missing. The rest of the same download waits too. Each video from the last month gets one quick look inside, and Spool remembers the good ones, so opening it stays fast. A file that's done but open in another program says that instead.

![Two files left off the list, one still downloading and one with parts missing](docs/downloading.png)

</details>

<details>
<summary><b>What counts as new</b></summary>

- Spool knows a file by its size and date, so renaming or moving it doesn't make it new.
- Skip the ones you don't want to rename, and they won't come up again.

</details>

## New in 2.0

Spool has a new black, gray and yellow look, and it's built for renaming a whole library.

### Lots of shows at once

Add as many folders as you like. Each show folds to one line that says what's left to do and what's missing. Rename them all, or open one and rename just that show.

![Six shows, each on one line with what needs renaming and which episodes are missing](docs/shows.png)

### A folder for every movie

Each movie gets a folder with its title and year, and the quality goes in the file name. Collections stay together.

![Four messy movie file names turned into tidy names, each in its own folder](docs/movies.png)

### Names your way

One window sets how folders and files are named, with an example of each. Pick a format or make your own.

![The File and folder names window, with choices for shows, movies and music](docs/names.png)

### Undo just one show

Every rename is saved in History. Undo all of it, or only the part you want back.

![The History tab with one part of a bigger rename ticked and ready to undo](docs/history.png)

### More in 2.0

Click one to see it.

<details>
<summary><b>See which episodes are missing</b></summary>

Spool tells you when a season or a whole series is complete. If it isn't, the missing episodes show in yellow.

![A show with five missing episodes listed in yellow](docs/missing.png)

</details>

<details>
<summary><b>Extras stay with their show</b></summary>

Trailers, deleted scenes, music and other extras stay in their folders and keep their names.

![Four extras listed under their own folders](docs/extras.png)

</details>

<details>
<summary><b>Subtitles find their movie</b></summary>

If a folder has one movie, every subtitle in it goes with that movie, whatever it's called. Subtitles in a Subs folder move out next to the movie, and get their language in the name when Spool can tell what it is.

![Three subtitles with odd names renamed to match their movie](docs/subtitles.png)

</details>

<details>
<summary><b>Fixes a show folder inside another</b></summary>

When a show sits in two folders with the same name, everything in the inner one moves up.

![A show folder inside another of the same name, about to be fixed](docs/twofolders.png)

</details>

<details>
<summary><b>Shows its progress</b></summary>

Big jobs show how far along they are and which file is being renamed.

![The progress bar partway through a rename](docs/progress.png)

</details>

<details>
<summary><b>Files it can't name are kept apart</b></summary>

Files that aren't part of a show or movie sit in their own box, by folder. They stay as they are unless you type a name.

![Two home videos in their own box, each with a link to type a name](docs/unknown.png)

</details>

<details>
<summary><b>YouTube videos you already have</b></summary>

Videos you have move to their own tab, so the list only shows what is new.

![The Already have tab with two videos in it](docs/have.png)

</details>

## More pictures

### Keeps the better copy

When you have an episode twice, Spool checks the picture, length and sound. It keeps the better one and tells you why. You can always pick the other.

![Two copies of an episode compared, with the 1080p one kept over a bigger 720p file](docs/duplicates.png)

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
