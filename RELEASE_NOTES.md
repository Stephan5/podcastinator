# Release notes

Newest first. A release's description on GitHub is its section here.

## Unreleased

### Changed

* **The subscribe sheet slides open and closed on phones.** Picking a show slides the sheet up from the bottom as the page behind fades, instead of it popping into place. The X, a tap outside it and Escape slide it back down the way a swipe does. Anyone who asks their phone to reduce motion still gets it straight away. Publish again to get it.

* **`audio prune --delete` won't delete more episodes than it keeps without `--force`.** A `feed.csv` that was emptied or cut short made every episode look orphaned, and `--delete` removed them from the bucket. It now stops before deleting anything and says how many it would delete and keep, as `audio download --sync --delete` already did. If you prune in a script after removing most of a feed's episodes on purpose, add `--force`.

* **Episode file names are numbered to at least three digits, as in `008-episode-title.mp3`.** They were padded to the number of digits in the episode count, so a feed renamed every episode in the bucket when it reached 10 or 100 episodes. Now that only happens past 999. The next `audio upload` of a self-hosted feed with fewer than 100 episodes moves each episode to its new name, keeping its GUID. Then rebuild and publish straight away: until podcast apps fetch the new feed, any episode a subscriber hasn't downloaded yet points at the old name and won't play. `audio download --sync` renames an earlier download to match without downloading it again.

### Fixed

* **Episode links with more than one query parameter work in podcast apps.** `build` escaped the `&` in an episode's audio URL twice, so `?a=1&b=2` reached apps as `?a=1&amp;b=2` and everything after the first parameter was lost. Episodes keep their GUIDs, so subscribers won't see them again. Rebuild your feeds and publish again.

* **`audio download` names files the way `audio upload` does, so it keeps every episode.** Files were named after the end of their URL, so on hosts that call every episode `media.mp3`, each download overwrote the last, `--sync` only fetched the first, and `local.csv` pointed every episode at that one file. Each file is now named from the episode's number and title (`001-episode-title.mp3`), as it is in the bucket. Nothing changes for self-hosted feeds. For a download of a feed that isn't self-hosted, run `audio download <feed> <dir> --sync`: it renames the files it can match by size and downloads the rest.

* **`status` and `update` work with a feed that has no `feed.csv` yet.** A feed directory with only a `feed.json` made `status` stop with "no such file" and print nothing, and `update` refuse to fetch its episodes. `status` now lists it with no episodes, and `update` fetches every episode from its source.

* **`build` refuses a description that would break the feed.** Descriptions go into `feed.xml` as they are in `feed.csv`, so a hand-written one with a bare `&`, like `Q&A`, made the whole feed invalid and podcast apps stopped reading it. `build` now stops before writing anything, naming the episode, so you can escape it (`&amp;` for `&`, `&lt;` for `<`) as `import` does.

* **`audio upload` and `audio download` no longer hang on a host that stops answering.** The requests that ask for an episode's size now give up after 10 seconds, and a download gives up if the host hasn't started sending within 10 seconds. Both used to wait forever, which could leave a CI run stuck until it was killed. A slow download that is still sending isn't cut off. `build`'s episode-length lookups now give up after 10 seconds too, down from 30.

* **`import` and `update` keep episodes that share a date in the source's order.** When a show published several episodes with the same date, as when a whole season goes up at once, they could land in `feed.csv` in a shuffled order, and be numbered and named that way. They now keep the order the source lists them in, oldest first. Feeds already imported are unchanged; fix the order in `feed.csv` by hand if it's wrong.

* A `feed.csv` is no longer left empty or cut short if writing it fails partway, as on a full disk. It's written to `feed.csv.tmp` first and swapped in once complete, so the episodes and their GUIDs survive.

## 0.24.0

### Added

* **Swipe the subscribe sheet down to close it on phones.** Once it's scrolled to the top, drag it down past a quarter of its height or flick it, and it slides away. A shorter drag springs back. Publish again to get it.

### Changed

* **Titles on the index page wrap in balanced lines.** The page heading, show titles on cards, tiles and the subscribe panel, and author names now split into lines of even length instead of leaving one word on its own. The tagline under the heading wraps to fill the width without a lone last word. Publish again to get it.

### Fixed

* **The close button no longer opens with a ring round it on phones.** Opening the subscribe sheet used to put focus on the X, and Safari drew a focus ring as if it had been selected. The sheet itself now takes focus; Tab still goes to the X first. Publish again to get it.

## 0.23.0

### Changed

* **Feeds and the index page ask harder not to be found.** Every feed now carries `itunes:block` and `podcast:block`, so podcast directories that honour them don't list it; subscribing by URL works as before. The index page also asks search engines not to cache it or index its images, and no longer sends its address as a referrer. Rebuild your feeds and publish again. To cover audio and images too, add an `X-Robots-Tag` header in CloudFront, as the README now describes.

## 0.22.1

### Changed

* The favicon is an amber cassette on near-black, matching the page, instead of the reverse. Publish again to get it.

## 0.22.0

### Changed

* The index page has a double line under its heading and above its footer.
* The link preview card has a double line under its description.
* The index page's footer text wraps in balanced lines.
* “Made with podcastinator” and each show's “Website” link open in a new tab.
* Apostrophes in titles are no longer swapped for curly ones.

## 0.21.0

### Changed

* **The index page and link preview card are tidied.** The cassette on the card is a plain amber outline, the same amber as the page's, instead of a filled tile. Headings are semibold, not bold, and the section labels ("Favourites", "Archive", "Feed URL") are sentence case, not tracked capitals. The selected show gets a lighter surface behind its amber outline, the feed URL box has a solid border, and "Website" has a line arrow in place of the text one. The "Made with podcastinator" credit moved from the end of the footer text to a small line under the page title, lined up with it. The card's title wraps in balanced lines, so a title like "Stephan’s Podcast Cache" breaks as "Stephan’s / Podcast Cache" instead of leaving one word on the second line. Apostrophes in the title are drawn curly in headings, since the straight one looks like a tick in this font. Buttons and links now fade colour on hover and show a visible focus ring for keyboard users. Publish again to get it; the card is re-uploaded once, since its drawing changed.

## 0.20.3

### Changed

* **The link preview card breaks its description at commas.** A description of two clauses, such as "A small archive of podcasts and radio shows, just in case they vanish.", now wraps with a line to each clause instead of in the middle of one, and lines are balanced so there's no short tail. Publish again to get it; the card is only re-uploaded if its text or covers changed, and this changes how it's drawn, so the next publish after upgrading uploads it once.

## 0.20.2

### Fixed

* **`publish` re-uploaded the link preview card every time.** The card is a screenshot, which isn't the same bytes twice, and its random covers changed on every run, so publishing with nothing new still uploaded it. The random covers are now the same until your feeds change, and the card is uploaded only when what it's drawn from has changed, tracked in a bit of metadata on the object in the bucket. The first publish after upgrading uploads it once more to add that. If you've given a restricted role `s3:GetObject`/`s3:PutObject` on `og-image.png`, nothing more is needed.

## 0.20.1

### Changed

* **The link preview card has a new look and picks its covers differently.** It's now the icon, title, description and counts centred, with a reel of film down each side holding up to twelve covers, in place of the grid of four. Covers are your favourites, then recently updated shows, then random ones, so the card changes each time you publish. A long description is shrunk to fit rather than cut off. Publish again to get it.

## 0.20.0

### Added

* **Sharing the index page URL in a messaging app shows a preview card.** `publish` draws an `og-image.png` styled like the site, with its title, description, show and episode counts and the cover art of up to four feeds, uploads it beside `index.html`, and the page now carries the Open Graph tags that point at it. Publish again to get it; `site <dir>` writes it too. If publishing uses a restricted role, add `<bucket>/og-image.png` to its `s3:GetObject`/`s3:PutObject` resources (the README's policy has it). It needs Chrome, Chromium or Brave installed (set `PODCASTINATOR_CHROME` if it isn't found) and a `hosting.json`, since the card's URL has to be absolute; without either, `publish` warns and the page has no preview image. Apps cache previews, so an already-shared link can take a while to update.

### Changed

* **Built with Go 1.27.5**, up from 1.27.3, for the latest standard library fixes. Nothing to do if you install a release binary; if you build from source, you need Go 1.27.5 or newer.

## 0.19.0

### Added

* **The index page footer links to podcastinator on GitHub.** A small “Made with podcastinator” link, so people who land on your site can find the tool. Rebuild the site to get it.

## 0.18.0

### Added

* **`audio upload` can keep a local copy of the audio it uploads.** Add an `archive.json` with a `"dir"` to the feed directory and each episode is downloaded to `<dir>/<feed>/items/`, then uploaded from there, rather than streamed straight into the bucket, so you get an archive without downloading everything again with `audio download`. The archive has the same layout as `audio download`'s, `local.csv` included, so `audio download --sync` keeps it up to date. `"exclude"` lists feeds not to archive. `update --build` archives the same way. If the folder doesn't exist, as with an unplugged drive, it stops rather than creating it; `--no-archive` skips archiving for one run and `--archive <dir>` archives elsewhere. Episodes already in the bucket aren't downloaded again: it says how many are missing from the archive, for `audio download --sync` to fetch. See the README.
* **`audio download --sync` brings an earlier download up to date** rather than downloading everything again. It finds each episode among the files already there, renaming any whose name has changed since (different zero padding, renumbered, an episode number added to the title, an `-audio` suffix dropped, or failing all those, a file exactly the episode's size), downloads what's missing or a different size, and lists files no longer in the feed without touching them, or with `--delete` deletes them, so the download matches the feed exactly. `--delete` stops before changing anything if it would delete more files than it keeps, which is what a truncated `feed.csv` looks like; `--force` overrides that. `--dry-run` reports what it would do. `<dir>` is the folder holding each feed's folder, as without `--sync`; it stops if given the feed's own folder, rather than downloading the whole feed again. See the README.

### Fixed

* **`audio download` no longer replaces a good file with a partial one** when a download fails partway: each file is written to `<name>.part` and only renamed into place once it's complete.

## 0.17.0

### Added

* **Favourites on the index page.** `site.json` takes an optional `"favourites"`, a list of feed directory names, shown first as cards in that order. A name that isn't a feed stops `publish`.

### Changed

* **`build` prints a line per feed rather than every episode**: `myshow: wrote myshow/feed.xml (42 episodes)`, `myshow: no changes (42 episodes)` or `myshow: skipped, no feed.csv`, plus a line when it gives episodes GUIDs. `--verbose` (`-v`) brings back the show's details and each episode's title, date, URL and length. `update --build` takes `--verbose` too.
* **`audio upload` only prints the episodes it does something with**: `myshow: episode 42, "Title": downloading and uploading to S3`, then `myshow: updated 1 episode(s) in feed.csv` or `myshow: nothing to upload`. Episodes already at their destination aren't listed. `--verbose` brings back the bucket details and every episode's source and destination URLs, skipped ones included. `update --build` uploads the same way, and its `--verbose` covers both steps.
* **"New this month" is now "Recently updated"**: shows with an episode in the last year, newest first, so the section doesn't empty out after a month without updates. Cards give the latest episode's date, in green if it's in the last 30 days.
* Section labels say how many shows they hold, with a rule out to the edge in place of the green dot.
* The page has a cassette favicon in place of the amber circle, and the cassette and the site's title sit in the footer rather than a dot beside the heading.
* Text wraps better: the tagline is wider and balances its lines, a show's episode count and latest episode get a line each, and on phones a description cut to three lines has a More button.

## 0.16.0

### Fixed

* **`dates --from` says when it isn't given a strftime format**, and suggests one: `--from 'DD/MM/yyyy'` now fails with `try "%d/%m/%Y"` up front, rather than with a parse error on the first date that didn't mention strftime at all.
* `dates` reads `%m` as one or two digits, like `%d`, so `5/3/2024` parses with `%d/%m/%Y`.

### Added

* **An index page listing every feed.** Add a `site.json` with a title, and optionally a description to show under it, to the feed directory and `publish` uploads an `index.html` to the root of the bucket, with each show's cover art, description and episode count, and buttons to subscribe in Apple Podcasts, Overcast, Pocket Casts or AntennaPod or copy the feed URL. It's rebuilt from every feed on each publish, so it never goes stale, and works as a sheet on phones. Each feed also gets a 400px `thumb.jpg` for it. The CI role's policy needs `*/thumb.jpg` and `index.html` adding, and it's served at `/index.html`, or at `/` too with CloudFront's default root object set to `index.html`; see the README. `site <dir>` writes the page locally to preview it. Without a `site.json` nothing changes.
* `dates` supports `%y`, the two-digit year.

## 0.15.0

### Added

* **`update --build` refreshes a feed in one go**: it adds the new episodes, uploads their audio if the feed hosts its audio, and builds the feed. A feed counts as hosting its audio when any of its episodes is already in the bucket, so feeds that point at their source's audio keep doing so. It picks up where a failed run left off, so rerunning it after a dropped upload finishes the job.

## 0.14.0

### Fixed

* **`build` retries an episode's `HEAD` request when it gets a 5xx or loses its connection**, twice, 12 and then 24 seconds later, rather than failing the build. Rebuilding every feed sends thousands, so the odd 503 from S3 or CloudFront could stop a rebuild of every feed partway. A host that refuses the connection or doesn't resolve still fails straight away.

### Changed

* `build` makes 8 `HEAD` requests at once by default, down from 16, to go easier on the host. `--concurrency` still sets it.

## 0.13.0

### Fixed

* **`audio upload` no longer loses its progress when it fails.** It saved the CSV only after the last episode, so a dropped connection on episode 404 of 450 left the first 403 uploaded but still pointing at their source, and a rerun downloaded them all again. It now saves the CSV after each episode, tries a failed download up to three times, and points an episode whose file is already at its destination at it rather than downloading it again (unless its size differs from the source's), which also rescues runs that failed before this fix.

## 0.12.0

### Removed

* Feeds no longer carry `<copyright>none</copyright>`, which claimed something podcastinator can't know. Feeds count as stale after upgrading, so rebuild them.

## 0.11.1

### Removed

* **Episode durations**, added in 0.11.0. Most podcast MP3s have no header giving their length, so `durations` could only estimate it from the bitrate, which is a few percent out for variable-bitrate files, for a length apps only show before an episode is downloaded. The `durations` command, the `duration` column and `<itunes:duration>` are gone, and `import` and `update` no longer copy durations from the source. Feeds don't need rebuilding.

## 0.11.0

### Added

* **Episode durations.** `feed.csv` has a new `duration` column, in seconds, which `build` writes out as `<itunes:duration>`, so apps can show how long an episode is before downloading it. The new `durations` command fills it in for episodes without one by running `ffprobe` (part of ffmpeg) on their audio, which reads only as much of each file as it needs. `import` and `update` copy durations from the source feed where it has them. CSVs without the column still work, and anything that rewrites the CSV adds it. Feeds count as stale after upgrading, so rebuild them.

### Changed

* **Feeds no longer add text of their own to descriptions.** An episode without a description used to get `<title> - Episode <n> of <show>`, which only repeated what apps show already; now it has none. Every episode's description also ended with a "Generated using Stephan5/podcastinator" link, and the show's description was wrapped in HTML with a line of the same; both are gone, leaving the credit to `<generator>`, which listeners don't see.
* The show's description is also written as `<itunes:summary>`, which some apps read instead of `<description>`. A show without one gets its title, as RSS requires a description.
* The cover art is also written as `<itunes:image>`, which Apple requires and most apps look for before RSS's own `<image>`.

## 0.10.0

### Changed

* **A feed built by a podcastinator that builds feeds differently counts as out of date**, so `status` shows it as `stale` and `publish` refuses it until it's rebuilt. Before, only changes to `feed.csv`, `feed.json` or `hosting.json` did, so upgrading to a release like 0.9.0 left feeds built the old way looking up to date. Releases that don't change `build`'s output don't make feeds stale. This release counts as a change, so rebuild every feed once after upgrading.

## 0.9.0

### Changed

* Episode titles are no longer prefixed with their number (`12: Title`). Apps that show `<itunes:episode>`, which every episode has carried since 0.7.0, number them already, so the prefix doubled up. GUIDs don't change, so subscribers see the new titles on the same episodes rather than new ones.

### Removed

* `publish` no longer writes `index.json` or `podcasts.opml`; nothing used them. Its check that the public URL works now fetches a feed it uploaded instead of `index.json`. Copies already in the bucket are left there, so delete them by hand.

## 0.8.0

### Changed

* **Episode audio is served from `public_url`**, like feeds and cover art, rather than its S3 URL, so a CloudFront distribution in front of the bucket serves it too. `audio upload` gives new episodes their public URL, and points episodes already in the bucket by their S3 URL at their public one without moving them. Since GUIDs are stored, changing an episode's URL doesn't make it new to subscribers. Without `public_url`, nothing changes.

### Fixed

* `audio prune`, `audio upload` and `status` recognise audio in the bucket by its public URL as well as its S3 URL. Before, an episode whose CSV row had its public URL counted as not hosted, `audio upload` downloaded and re-uploaded it, and **`audio prune` reported it as an orphan, so `--delete` would have deleted it**.

## 0.7.0

### Added

* `"type": "serial"` in `feed.json` marks a show as meant to be heard in order, as `<itunes:type>serial</itunes:type>`, which Apple Podcasts and other apps that honour it list oldest first. Leave it out, or set `"episodic"`, for newest first as before.
* Every episode carries an `<itunes:episode>` number, its position in the CSV, which Apple requires for serial shows.

## 0.6.0

### Removed

* Generated feeds no longer carry `<itunes:new-feed-url>`. It pointed at the feed's own URL so subscribers on an old URL would follow it over; with that move done, it's dropped. To move a feed, redirect the old URL instead.

## 0.5.0

### Changed

* `build` looks up episode lengths 16 at a time instead of one by one, which makes it about ten times faster on a large feed. `--concurrency` changes how many; lower it if a host rate-limits you. Each lookup now times out after 30 seconds, where an unresponsive host used to hang the build.

### Fixed

* `import` and `update` skip items without an `<enclosure>`, such as text posts and trailers. They used to take the item's `<link>` as its audio, which is usually the episode's web page, so `build` published an enclosure pointing at HTML.

## 0.4.0

The commands are reorganised around the three jobs: importing a feed, building it and hosting it. Every command that acts on feeds names them by slug (`build example-show`, not a path to its CSV), and every one that can act on all of them does when none are named.

### Changed

* **Renamed commands.** `regenerate` and `csv2rss` are now `build`, `rss2csv` is `import`, `selfhost` is `audio upload`, `selfhost-orphans` is `audio prune`, `archive` is `audio download` and `pubdate` is `dates`. The old names are gone.
* **Feeds are arguments, not `--feed`.** `build` and `publish` take any number of feed names: `publish example-show`, not `publish --feed example-show`. `--exclude` takes a comma-separated list as before.
* **Config lives only in `feed.json` and `hosting.json`.** The `--title`, `--description`, `--author`, `--website`, `--image-url`, `--feed-url`, `--delimiter`, `--bucket`, `--region` and `--prefix` flags are gone; set the matching keys instead. `--feed-dir` now works on every command.
* **Episode GUIDs are stored in a new `guid` column in `feed.csv`, and new episodes get UUIDs.** A GUID used to be the episode's URL, so moving the audio made podcast apps treat it as a new episode, which is why `selfhost` had to run before anyone subscribed. Now `build` gives each episode a GUID once and it never changes, so `audio upload` is safe at any time. Episodes already published keep their URL as their GUID, taken from the existing `feed.xml` and written exactly as before, so subscribers don't see them again. CSVs without the column still read.
* **`publish` refuses stale feeds.** `build` stamps each `feed.xml` with a hash of its `feed.csv`, `feed.json` and `hosting.json`, and `publish` fails if any feed it would upload doesn't match, where it used to upload whatever was on disk. **Feeds built by 0.3.0 have no stamp, so run `podcastinator build` and commit the result, `feed.csv`'s new `guid` column included, before publishing with 0.4.0. Run it with each feed's existing `feed.xml` in place, as that's where the published GUIDs come from.**
* `audio prune` deletes with `--delete`, which was `--delete-orphans`.
* `dates` takes the input format as `--from`, which was `--input-format`, and it's now required.
* `audio download` takes a feed name rather than a directory, and no longer skips a `cmd.sh`.

### Added

* `import` fetches a URL as well as a local file, and writes `feed.json` and `image.jpg` as well as `feed.csv`, rather than printing what to put in them. It prefers `itunes:image` to `<image>`, converts PNG cover art to JPEG, and won't overwrite an existing feed without `--force`.
* `update` appends episodes newer than a feed's latest from its `source`, a new `feed.json` key that `import` sets.
* `status` shows each feed's episode count, latest episode, whether it's built and up to date, how much of its audio is self-hosted, and with `--remote` whether the bucket has its current `feed.xml` and `image.jpg`.
* `init` creates the feed directory and, with `--bucket`, `hosting.json`.

### Fixed

* Imported descriptions are HTML-escaped, and titles and descriptions have their whitespace, newlines included, collapsed to single spaces. `rss2csv` wrote them raw, so a description with HTML built into invalid XML, and one with a newline broke the CSV.
* Importing no longer takes a feed's `<atom:link>` for its website, which happened when it came after `<link>`.
* `feed.json` is written with `&` rather than `\u0026`.

## 0.3.0

### Changed

* **`feed.json`'s `image_url` and `feed_url` are now `image` and `feed`**, to match `website`. The old keys are ignored, so rename them in your own `feed.json` files. The `--image-url` and `--feed-url` flags, and the keys in the published `index.json`, are unchanged.

### Added

* `podcastinator --version`.
* Each release has binaries for Linux (amd64) and macOS (Apple Silicon and Intel) attached, with their SHA-256 checksums, for installing without Go.

## 0.2.0

### Changed

* **`feed.json`'s `website_url` is now `website`.** The old key is ignored, so a feed that still uses it gets the default website link, this repo, until it's renamed.

## 0.1.0

The first release, split out of `Stephan5/podcasts`, which held both this tool and my own feeds.

* Builds podcast RSS feeds from CSVs (`csv2rss`, `regenerate`), and CSVs from existing feeds (`rss2csv`).
* Copies episode audio into an S3 bucket (`selfhost`), finds audio nothing points at (`selfhost-orphans`), and publishes feeds, cover art, `index.json` and `podcasts.opml` to the bucket (`publish`).
* Downloads a feed's episodes (`archive`) and reformats dates (`pubdate`).
* Installs with `go install github.com/Stephan5/podcastinator/cmd/podcastinator@latest`. The binary is `podcastinator`.
* A feed's website link defaults to this repo, rather than its directory in `Stephan5/podcasts`.
