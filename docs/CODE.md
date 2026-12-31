# How the code is laid out

- `parse.go` reads filenames.
- `meta.go` and `tvdb.go` look up shows (TheTVDB, TMDB, TVmaze) and movies (TMDB). `match.go` picks the site that best fits the files.
- `anidb.go` covers anime, `music.go` reads song tags and matches by sound (AcoustID), `saved.go` reads what FileBot stored in files it renamed.
- `titles.go` checks the title already in a filename against the matched episode.
- `along.go` renames captions, `.nfo` and `.txt` files with their episode.
- `better.go` compares two copies of an episode and keeps the better one.
- `shelve.go` moves episodes out of the wrong season's folder.
- `lift.go` moves episodes out of folders of their own and removes those folders.
- `library.go` finds what is new in the media folders since the last look.
- `across.go` moves movies and shows that are in each other's library.
- `file.go` puts loose episodes in their show's season folder.
- `finished.go` spots files that are still downloading.
- `folders.go` renames season folders to match the episodes inside.
- `nested.go` renames shows' own folders, and fixes a show folder inside another of the same name.
- `movies.go` gives movies a folder each and reads their quality.
- `extras.go` spots trailers, clips and songs that belong to a show.
- `guess.go` names a file from its own name when no site has a match.
- `counted.go` handles shows numbered straight through, such as 019 in the Season 2 folder.
- `whole.go` checks whether your seasons are complete, which helps choose between lists.
- `bytitle.go` numbers a file by its title when the number in its name disagrees.
- `rename.go` plans, renames and undoes. It never replaces an existing file.
- `youtube.go` lists and downloads with yt-dlp. `ytseasons.go` numbers a show by its season playlists. `owned.go` checks your media folders for videos you already have.
- `main.go` serves the window to this computer only.
- `ytcache.go` remembers lists from YouTube so they open at once.
- `release.go` looks for a new version on GitHub, downloads it and checks it.
- `update.go` swaps in a new version saved as `Spool-source/update/Spool.new.exe`.
- `pick_windows.go` opens the Windows folder window.
- `web/` is the window. `winres/` holds the icon and Windows settings, already built into `rsrc_windows_amd64.syso`.

Settings and undo history live in `%APPDATA%\Spool`.
