# podcastinator
![](https://github.com/Stephan5/podcastinator/actions/workflows/main.yml/badge.svg)

A CLI for building podcast RSS feeds from CSVs and hosting them yourself in S3. Each feed is a directory holding a CSV of episodes and a little metadata. `podcastinator` can import that from an existing podcast's feed, builds a `feed.xml` from it, can copy the episode audio into your bucket, and publishes the feeds there for any podcast app to subscribe to.

It's handy for archiving shows that are disappearing, stitching together episodes from different sources into one feed, or turning a pile of audio files into something your podcast app understands.

## Install

```shell
go install github.com/Stephan5/podcastinator/cmd/podcastinator@v0.24.0
```

Or download a binary for Linux or macOS from the [latest release](https://github.com/Stephan5/podcastinator/releases/latest), or build from a clone, which writes `build/podcastinator`:

```shell
make build
```

macOS blocks binaries downloaded from the internet that aren't signed. Clear the flag before the first run: `xattr -d com.apple.quarantine podcastinator`.

## Quick start

```shell
podcastinator init --bucket my-podcast-bucket --public-url https://podcasts.example.com
podcastinator import https://example.com/podcast.rss   # creates feed/<show>/
podcastinator audio upload <show>                       # optional: host the audio too
podcastinator build                                     # builds feed/<show>/feed.xml
podcastinator publish                                   # subscribe at <public_url>/<show>/feed.xml
```

`podcastinator status` shows where each feed has got to. Commands look for `./feed` in the current directory; `--feed-dir` points them elsewhere. Commands that take `[feed...]` act on every feed when none are named.

To make a feed by hand rather than importing one, [`example/`](example) is a complete feed directory to copy:

```
feed/
  hosting.json        ← where feeds are hosted (shared by every feed)
  site.json           ← optional: publish an index page of every feed
  archive.json        ← optional: keep a local copy of the audio you upload
  example-show/
    feed.json         ← title, description, author, website
    feed.csv          ← one row per episode
    image.jpg         ← cover art (Apple wants 1400–3000px square)
```

```shell
cp -r example/feed ./feed
# edit feed/hosting.json to point at your bucket
podcastinator build example-show
podcastinator publish
```

### The CSV

Columns are `title`, `description`, `date`, `url`, `guid`, separated by the ASCII unit separator (`\x1F`) by default so titles and descriptions can contain commas and quotes without escaping. There's no quoting at all. Descriptions are stored HTML-escaped (`&lt;p&gt;`), as they go into the feed verbatim. Dates must be RFC 2822 (`Mon, 06 Jan 2025 09:00:00 GMT`); `dates` converts other formats. An episode with an empty description has none in the feed.

Episodes are numbered in CSV order. The `guid` is what podcast apps identify an episode by, so it must never change. Leave it empty on a new row and `build` fills it in with a UUID; after that, the episode's URL can change (say, when `audio upload` moves it into your bucket) without apps seeing it as new. CSVs without the column still work, and `build` adds it. Episodes already published before the column existed keep their URL as their GUID, taken from the existing `feed.xml`, so subscribers don't see them again.

### `feed.json`

```json
{
  "title": "Example Show",
  "description": "A two-episode feed showing the layout podcastinator expects.",
  "author": "Example Author",
  "website": "https://example.com/example-show"
}
```

| Key           | Required | What it is                                                                                     |
|---------------|----------|------------------------------------------------------------------------------------------------|
| `title`       | Yes      | The show's name.                                                                               |
| `description` | No       | The show's description, written as `<description>` and `<itunes:summary>`. Defaults to the title. |
| `author`      | No       | Who makes it.                                                                                  |
| `website`     | No       | The show's own site, the feed's `<link>`. Defaults to this repo.                               |
| `image`       | No       | The cover art's URL, written as `<itunes:image>` and `<image>`. Defaults to `<public_url>/<slug>/image.jpg`, from `hosting.json`. |
| `feed`        | No       | The feed's own URL, its self link. Defaults to `<public_url>/<slug>/feed.xml`, from `hosting.json`. |
| `delimiter`   | No       | The CSV's field separator. Defaults to the unit separator, `"\u001f"`.                           |
| `source`      | No       | The RSS feed the episodes came from, which `update` fetches new ones from. Set by `import`.    |
| `type`        | No       | `"serial"` for a show meant to be heard in order, which apps that honour `itunes:type` (Apple Podcasts does) list oldest first. Defaults to episodic, newest first. |

## Hosting

Hosting is configured once, in `feed/hosting.json`:

```json
{
  "bucket": "my-podcast-bucket",
  "region": "eu-west-2",
  "public_url": "https://podcasts.example.com"
}
```

`public_url` is the address that serves the bucket root, and defaults to `https://s3.<region>.amazonaws.com/<bucket>`. It applies to everything in the bucket: feeds, cover art and the episode audio that `audio upload` puts there. Episodes uploaded by versions before 0.8.0 have their S3 URL; podcastinator recognises either, and `audio upload` switches them to the public URL. The optional `prefix` puts everything under an S3 key prefix (default none). `podcastinator init --bucket <bucket>` writes the file for you.

The bucket ends up laid out as:

```
<prefix>/
  <feed>/
    feed.xml
    image.jpg
    001-episode-title.mp3  ← uploaded by audio upload
```

Podcast apps need to read everything in the bucket. The recommended setup keeps the bucket private and serves it through CloudFront, as below. Without CloudFront, make the objects public instead, with a bucket policy granting `s3:GetObject` on `arn:aws:s3:::<bucket>/*` to everyone.

podcastinator itself reaches the bucket through the AWS API with your credentials, so it works the same either way.

### Custom domain (CloudFront)

To serve everything from your own domain, map it straight onto the bucket root so `https://<domain>/<feed>/feed.xml` is the object `<feed>/feed.xml`, and let only CloudFront read the bucket:

1. Request an ACM certificate for the domain in **us-east-1**, the only region CloudFront takes certificates from ([AWS docs](https://docs.aws.amazon.com/AmazonCloudFront/latest/DeveloperGuide/cnames-and-https-requirements.html)), and validate it via DNS.
2. Create a CloudFront distribution:
   - Origin: the bucket's REST endpoint, `<bucket>.s3.<region>.amazonaws.com`, not its website endpoint.
   - Origin access: a new **origin access control** (OAC), signing requests, so CloudFront can read the private bucket ([AWS docs](https://docs.aws.amazon.com/AmazonCloudFront/latest/DeveloperGuide/private-content-restricting-access-to-s3.html)).
   - Alternate domain name: your domain, with the certificate from step 1.
   - Viewer protocol policy: redirect HTTP to HTTPS.
   - Cache policy `CachingOptimized`. It honours each object's `Cache-Control`, which `publish` sets to 5 minutes for feeds and a day for cover art, so they need no invalidations. Episode audio has no `Cache-Control`, so CloudFront keeps it for its default of a day; if you replace an episode's file or change its metadata, invalidate its path.
   - Default root object `index.html`, whether or not you publish the [index page](#index-page). Without one, a request for `/` goes to the bucket itself, and because the policy below lets CloudFront list the bucket, S3 answers with a list of every object in it. With no page, `/` is just a 404.
   - Response headers policy: a new one adding the custom header `X-Robots-Tag` with the value `noindex, nofollow, noarchive, noimageindex`, so search engines that fetch a feed, cover or episode are asked not to index it. S3 can't send this header itself. On a flat-rate Free or Pro plan, which don't allow your own response headers policies, use a CloudFront Function on **viewer response** instead:

     ```js
     function handler(event) {
       var response = event.response;
       response.headers['x-robots-tag'] = { value: 'noindex, nofollow, noarchive, noimageindex' };
       return response;
     }
     ```
   - No custom error responses, so a missing feed is a 404 rather than an HTML page podcast apps choke on.
3. Give the bucket a policy that only lets the distribution read it:

   ```json
   {
     "Version": "2012-10-17",
     "Statement": [
       {
         "Effect": "Allow",
         "Principal": { "Service": "cloudfront.amazonaws.com" },
         "Action": ["s3:GetObject", "s3:ListBucket"],
         "Resource": ["arn:aws:s3:::<bucket>", "arn:aws:s3:::<bucket>/*"],
         "Condition": {
           "StringEquals": { "AWS:SourceArn": "arn:aws:cloudfront::<account-id>:distribution/<distribution-id>" }
         }
       }
     ]
   }
   ```

   `s3:ListBucket` is what makes a missing file a 404 rather than a 403. It's also what lets `/` list the bucket if the distribution has no default root object; if you can't set one, drop `s3:ListBucket` and the bucket's ARN from this policy and live with 403s. Then turn on all four Block Public Access settings for the bucket.
4. Point a DNS record for the domain at the distribution.

Then set `public_url` to `https://<domain>`. `publish` checks that a feed it uploaded is reachable at `<public_url>/<feed>/feed.xml`, so a broken domain shows up there rather than in podcast apps.

To move an existing public bucket behind CloudFront: add the OAC to the origin and wait for it to deploy, replace the public bucket policy with the one above, check `https://<domain>/<feed>/feed.xml` still loads and the S3 URL now gives a 403, then turn on Block Public Access, which rejects a public policy so has to come last. Anything still using the bucket's S3 URLs stops working, including feeds built by podcastinator before 0.8.0, whose audio has S3 URLs: switch their URLs first (`audio upload` does it per feed).

### Index page

With a `site.json` in the feed directory, `publish` also puts an `index.html` at the root of the bucket (under the prefix) listing every feed: its cover art, host, description, episode count and the years it spans, with buttons to subscribe in Apple Podcasts, Overcast, Pocket Casts or AntennaPod and to copy the feed URL. Favourites are listed first. Shows with an episode in the last year come next under "Recently updated", newest first, worked out in the browser so that stays right between publishes. On a phone, tapping a show opens a sheet with its buttons, and only the apps available on that phone are shown.

The page also has link-preview tags, so sharing its URL in a messaging app shows a card. `publish` draws the card, `og-image.png`, from a page styled like the site, with its title, `description`, show and episode counts and the cover art of up to twelve feeds (favourites first, then recently updated ones, then random ones, the same ones until your feeds change) in reels of film down either side, and uploads it beside `index.html`. It screenshots that page in headless Chrome (Chrome, Chromium or Brave, found on your `PATH` or in `/Applications`, or named by `PODCASTINATOR_CHROME`) and needs a `hosting.json`, which is where the page's public URL comes from. Without either, `publish` warns and the page has no preview image.

```json
{
  "title": "My Podcasts",
  "description": "Shows I've saved, in case they disappear.",
  "favourites": ["example-show", "another-show"]
}
```

`description` is optional; it goes under the title and in the page's meta description. `favourites` is optional too: feeds by their directory name, shown first in that order. A name that isn't a feed stops `publish`.

The page is rebuilt from every feed's `feed.json` and `feed.xml` on each `publish`, so it's never out of date with the feeds, and nothing extra goes in the repo. Each feed also gets a `thumb.jpg`, its cover art cut to 400px square for the page. The page carries `noindex`, so search engines leave it out, and sends no referrer to the sites it loads from or links to, but anyone with the address can see it. It's always at `https://<domain>/index.html`, which `publish` checks and prints; to serve it at `https://<domain>/` as well, set the CloudFront default root object to `index.html`. `podcastinator site <dir>` writes the page and thumbnails to a directory to look at first.

### Moving a feed

If a feed's subscribers are on an old URL, change `hosting.json` (or `feed` in `feed.json`), `build` and `publish`, then have the old URL return a 301 redirect to the new one for a few weeks so podcast apps move over ([Apple: change the RSS feed URL](https://podcasters.apple.com/support/837-change-the-rss-feed-url)). Generated feeds don't carry `<itunes:new-feed-url>`.

### Publishing from CI

Keep your `feed/` directory in a repo of its own, commit the built `feed.xml` files, and publish on every push. `publish` refuses a feed whose `feed.csv`, `feed.json` or `hosting.json` changed since its `feed.xml` was built, or since a podcastinator release that builds feeds differently, so a push that forgets to rebuild fails rather than publishing a stale feed. With GitHub Actions and an IAM role assumed through GitHub's OIDC provider, no AWS secrets are stored anywhere:

```yaml
jobs:
  publish:
    runs-on: ubuntu-latest
    permissions:
      id-token: write
      contents: read
    steps:
      - uses: actions/checkout@v6
      - uses: actions/setup-go@v6
        with:
          go-version: stable
      - uses: aws-actions/configure-aws-credentials@v5
        with:
          role-to-assume: ${{ vars.PUBLISH_ROLE_ARN }}
          aws-region: eu-west-2
      - run: go install github.com/Stephan5/podcastinator/cmd/podcastinator@v0.24.0
      - run: podcastinator publish
```

Pin a version rather than `@latest`, so a change here can't change your feeds without you noticing.

The role's trust policy should only accept your repo's default branch:

```json
{
  "Version": "2012-10-17",
  "Statement": [
    {
      "Effect": "Allow",
      "Principal": {
        "Federated": "arn:aws:iam::<account-id>:oidc-provider/token.actions.githubusercontent.com"
      },
      "Action": "sts:AssumeRoleWithWebIdentity",
      "Condition": {
        "StringEquals": {
          "token.actions.githubusercontent.com:aud": "sts.amazonaws.com",
          "token.actions.githubusercontent.com:sub": "repo:<owner>/<repo>:ref:refs/heads/<branch>"
        }
      }
    }
  ]
}
```

`StringEquals` is exact and case-sensitive. If the job fails with `Not authorized to perform sts:AssumeRoleWithWebIdentity`, compare the `sub` with the failed attempts in CloudTrail:

```sh
aws cloudtrail lookup-events --region <region> \
  --lookup-attributes AttributeKey=EventName,AttributeValue=AssumeRoleWithWebIdentity \
  --max-results 5 --query 'Events[].CloudTrailEvent' --output text \
  | jq '{time: .eventTime, error: .errorCode, sub: .userIdentity.userName}'
```

Give the role an inline policy that can only touch the feed files, so a bad push can't touch the audio:

```json
{
  "Version": "2012-10-17",
  "Statement": [
    {
      "Effect": "Allow",
      "Action": "s3:ListBucket",
      "Resource": "arn:aws:s3:::<bucket>"
    },
    {
      "Effect": "Allow",
      "Action": ["s3:GetObject", "s3:PutObject"],
      "Resource": [
        "arn:aws:s3:::<bucket>/*/feed.xml",
        "arn:aws:s3:::<bucket>/*/image.jpg",
        "arn:aws:s3:::<bucket>/*/thumb.jpg",
        "arn:aws:s3:::<bucket>/index.html",
        "arn:aws:s3:::<bucket>/og-image.png"
      ]
    }
  ]
}
```

The last three are only needed for the [index page](#index-page); with a prefix, the page and its preview image are `<prefix>/index.html` and `<prefix>/og-image.png`. `s3:ListBucket` lets `publish` tell a missing file (404) from a forbidden one; `s3:GetObject` covers the `HeadObject` it uses to skip unchanged files.

## Commands

| Job       | Command                                      | Does                                                                  |
|-----------|----------------------------------------------|-----------------------------------------------------------------------|
| Set up    | `init [--bucket b --public-url u]`           | Creates `feed/` and `hosting.json`                                    |
| Import    | `import <url\|file> [--slug s] [--force]`    | Creates a feed from an existing podcast's RSS feed                    |
|           | `update [feed...] [--build]`                 | Adds new episodes from each feed's `source`, and with `--build` uploads, archives and builds them |
| Generate  | `build [feed...] [--exclude a,b] [--concurrency n]` | Builds `feed.xml` from `feed.csv` and `feed.json`                     |
|           | `dates <feed> --from <format>`               | Rewrites a hand-written CSV's dates as RFC 2822                       |
| Self-host | `audio upload <feed> [--archive dir]`        | Copies a feed's episodes into the bucket, and a local archive, and points its CSV at them |
|           | `audio prune <feed> [--delete]`              | Finds audio in the bucket the CSV no longer points at                 |
|           | `audio download <feed> <dir>`                | Downloads a feed's episodes for safekeeping                           |
|           | `publish [feed...] [--dry-run]`              | Uploads feeds and cover art to the bucket, and the index page if there's a `site.json` |
|           | `site <dir>`                                 | Writes the index page and thumbnails to a directory, to preview them  |
|           | `status [feed...] [--remote]`                | Shows where each feed is between import and publish                   |

`podcastinator <command> --help` has the details.

### `import`

```shell
podcastinator import https://example.com/podcast.rss
podcastinator import ~/Downloads/show.xml --slug my-show
```

Fetches the feed and writes `feed/<slug>/feed.csv` (oldest episode first), `feed.json` (title, description, author, website and `source`) and `image.jpg`, preferring `itunes:image` and converting PNGs to JPEG. Every episode gets a new UUID as its GUID. The slug comes from the show's title unless `--slug` says otherwise. It won't overwrite an existing feed without `--force`, which gives every episode a new GUID, so subscribers would see them all again.

### `update`

```shell
podcastinator update                         # every feed with a source
podcastinator update example-show
podcastinator update example-show --build    # and upload and build it
```

Re-fetches each feed's `source` and appends the episodes dated after the newest one in its CSV. It matches on date rather than URL, because self-hosted episodes no longer have their source URLs.

`--build` gets each feed ready to publish as well. A feed that hosts its audio, meaning any of its episodes is already in the bucket, has the rest uploaded as `audio upload` would, which needs AWS credentials that can write audio, and [archived](#archiving-audio) if there's an `archive.json` (or `--archive <dir>`; `--no-archive` skips it). A feed that doesn't host its audio keeps its source URLs, so run `audio upload` once by hand to start hosting a feed. Then any feed whose `feed.xml` is out of date is built; `--concurrency` works as it does for `build`. Both steps resume where a failed run left off, even when there's nothing new. Without `--build`, run `audio upload` and `build` afterwards.

### `build`

```shell
podcastinator build                               # every feed
podcastinator build example-show another-show     # just these
podcastinator build --exclude some-feed,another   # all but these
```

Writes `feed/<slug>/feed.xml` from its `feed.csv` and `feed.json`. Every feed carries `itunes:block` and `podcast:block`, asking podcast directories not to list it; subscribing by its URL still works. The feed and image URLs come from `feed` and `image` in `feed.json`, then their location in the bucket from `hosting.json`, and it fails if neither supplies them. Gives any episode without a GUID one, writing it to the CSV. Numbers each episode with `itunes:episode`, in CSV order; titles are left as they are in the CSV. Sends a `HEAD` request for each episode to fill in its length, 8 at a time by default; `--concurrency` changes that. One that gets a 5xx or loses its connection is tried twice more, 12 and then 24 seconds later, to outlast CloudFront caching the error. Skips writing if the feed hasn't changed. Each `feed.xml` ends with a comment holding a hash of its inputs and of the version of build's output format, which `publish` and `status` check; a release that changes what `build` writes bumps that format version, so feeds need rebuilding after upgrading to it.

### `dates`

```shell
podcastinator dates example-show --from "%b %d, %Y"
```

Parses the CSV's date column with a strftime format and rewrites it as RFC 2822. Backs up the original to `feed.csv.old`. Dates like `31/12/2023` take `--from "%d/%m/%Y"`; give it a pattern like `DD/MM/YYYY` instead and it suggests the strftime equivalent.

### `audio upload`

```shell
podcastinator audio upload example-show
```

Downloads each episode that isn't already in the bucket, uploads it to `<prefix>/<slug>/` with a numbered, slugified name (`001-episode-title.mp3`, numbered to at least three digits, so a feed reaching 10 or 100 episodes doesn't rename them all) and an audio `Content-Type`, and rewrites the CSV with the new URLs. Local `file://` URLs, relative to the feed directory, are uploaded directly, and an episode already in the bucket by its S3 URL is pointed at its `public_url` one. Episodes keep their GUIDs, so subscribers don't see moved episodes as new.

The CSV is saved after each episode, so a run that fails partway, or is stopped, keeps what it uploaded; run it again to carry on. A download that fails partway is tried up to three times. An episode whose file is already at its destination, from a run that stopped before saving the CSV, is pointed at it without being downloaded again, unless its size differs from the source's.

#### Archiving audio

With an `archive.json` in the feed directory, `audio upload` keeps a copy of every episode it downloads, so you have the audio locally as well as in the bucket without downloading it twice:

```json
{
  "dir": "~/Podcasts/archive",
  "exclude": ["some-feed"]
}
```

Each episode is downloaded to `<dir>/<feed>/items/`, under the name it gets in the bucket (`001-episode-title.mp3`), then uploaded from there. Episodes uploaded from a local `file://` URL are copied in too. It copies the feed's files alongside and writes `local.csv`, the same layout as [`audio download`](#audio-download), so `audio download <feed> <dir> --sync` brings the archive up to date later. An episode already in the archive at the source's size isn't downloaded again, so a run stopped between the download and the upload carries on from the archive.

| Key       | Required | What it is                                                                 |
|-----------|----------|----------------------------------------------------------------------------|
| `dir`     | Yes      | The folder holding each feed's archive. An absolute path or one starting with `~/`, never relative, which would put the audio in the repo. |
| `exclude` | No       | Feeds not to archive, by directory name. A name that isn't a feed stops `audio upload`. |

If `dir` doesn't exist, as when it's on a drive that isn't plugged in, `audio upload` stops before uploading anything rather than creating it. `--no-archive` skips archiving for one run, and `--archive <dir>` archives to another folder, ignoring `archive.json`. `update --build` takes both.

Episodes already in the bucket aren't downloaded again just to archive them: `audio upload` says how many aren't in the archive, and `audio download <feed> <dir> --sync` fetches them. `publish` and CI never read `archive.json`, so it's safe to commit.

### `audio prune`

```shell
podcastinator audio prune example-show                     # report
podcastinator audio prune example-show --delete            # and delete
podcastinator audio prune example-show --fail-on-orphans   # exit 2 if any
```

Compares the objects under `<prefix>/<slug>/` with the URLs in the CSV and reports, and with `--delete` deletes, files nothing points at. `feed.xml` and `image.jpg` are never orphans. `--delete` stops before deleting anything if it would delete more files than it keeps, as a `feed.csv` cut short would make it; check the CSV, then add `--force` to delete them anyway.

### `audio download`

```shell
podcastinator audio download example-show ./archive
podcastinator audio download example-show ./archive --sync --dry-run   # report what --sync would do
podcastinator audio download example-show ./archive --sync             # bring an earlier download up to date
podcastinator audio download example-show ./archive --sync --delete    # and delete files no longer in the feed
```

Downloads all episode audio to `archive/example-show/items/` (`<dir>` is the folder that holds each feed's folder, not the feed's own), copies the feed's files alongside, and writes a `local.csv` with `file://items/<filename>` URLs. Each file is named as [`audio upload`](#audio-upload) names it in the bucket, from the episode's number and title (`001-episode-title.mp3`), whatever its URL is called, so a self-hosted feed's files have the same names here as in the bucket. Each file is downloaded to `<name>.part` and renamed into place once complete, so a failed download never replaces a good file.

`--sync` brings an earlier download up to date without downloading it all again. It sends a `HEAD` request for each episode to get its size, 8 at a time by default (`--concurrency` changes that), then finds each episode among the files already in `items/`, renaming any whose name has changed since:

| Match        | Example                                                                  |
|--------------|--------------------------------------------------------------------------|
| `padding`    | `7-pilot.mp3` → `007-pilot.mp3`                                          |
| `renumbered` | `105-pilot.mp3` → `104-pilot.mp3`                                        |
| `title`      | `157-pilot.m4a` → `157-156-pilot.m4a`, `12-pilot-audio.mp3` → `12-pilot.mp3` |
| `size`       | any file exactly the same size as the episode                            |

A match is only taken when it's the only one: two files that could both be an episode are left alone. If there's no earlier download in `items/` it says so before downloading everything, and stops if `<dir>` looks like the feed's own folder. It then downloads the episodes it didn't find and any whose size differs from its URL's, retrying a failed download twice, lists files no episode matched without touching them, and writes `local.csv`. With `--delete` it deletes those files instead, so `items/` matches the feed exactly; it stops before changing anything if that would delete more files than it keeps, as a truncated `feed.csv` would, and `--force` deletes them anyway. It prints a line for each episode it renames or downloads, and exits non-zero if any fail; run it again to retry.

### `publish`

```shell
podcastinator publish                  # every feed
podcastinator publish example-show     # just this one
podcastinator publish --dry-run        # report what would change
```

Uploads each feed's `feed.xml` and `image.jpg` to `<prefix>/<slug>/`. With a `site.json`, also uploads the [index page](#index-page) and each feed's `thumb.jpg`, rebuilt from every feed even when only some are named. Files that already match the bucket by ETag are skipped. Refuses to upload anything if a feed's `feed.xml` is out of date with its `feed.csv`, `feed.json` or `hosting.json`, or was built by a version that builds feeds differently. Never touches episode audio.

### `site`

```shell
podcastinator site preview
open preview/index.html
```

Writes the [index page](#index-page) that `publish` would upload, and each feed's thumbnail, to a directory laid out as in the bucket. Needs a `site.json`. A feed whose `image.jpg` can't be read as a JPEG gets a warning and is shown with its full-size image.

### `status`

```
$ podcastinator status
FEED           EPISODES   LATEST                 BUILT   AUDIO            SOURCE
another-show   214        2024-11-02T06:00:00Z   stale   214/214 hosted   yes
example-show   2          2025-01-13T09:00:00Z   ok      0/2 hosted       -
```

`BUILT` is `ok`, `stale` (rebuild it) or `missing`. `--remote` adds a `PUBLISHED` column comparing the local `feed.xml` and `image.jpg` with the bucket's, which needs AWS credentials.

## Development

```shell
make test               # unit tests (internal/... cmd/podcastinator/...)
make test-integration   # build the binary and run the black-box tests in test/
make test-all           # both
```

`TestImportFixture` imports [`test/testdata/import/source.xml`](test/testdata/import/source.xml), a feed shaped like a third-party host's, and compares the result with the files in `want/`; add a case by editing the source and the expected files together.

The `publish` and `audio prune` integration tests need an S3 endpoint (`AWS_ENDPOINT_URL`) and skip without one. CI runs them against [SeaweedFS](https://github.com/seaweedfs/seaweedfs); see `.github/workflows/main.yml` to do the same locally.

### Releasing

Changes note themselves at the top of [`RELEASE_NOTES.md`](RELEASE_NOTES.md), under `## Unreleased`, as they're merged. Older versions' sections stay below as the history. To release, cut the version on `master`, push it, then tag it and push the tag:

```shell
make cut V=0.10.0   # sets version.go, the README's go install lines and the notes' heading, commits "cut v0.10.0" and shows it
git push
make release        # git tag v<version> && git push origin v<version>
```

`cut` refuses unless `V` is newer than the current version and not yet tagged, you're on a clean `master` that matches `origin/master`, and `## Unreleased` has notes. `release` refuses unless you're on a clean `master` that matches `origin/master`, the version isn't already tagged, and the release notes have its section, so a bad tag never reaches GitHub. Pushing the tag runs the tests, builds binaries for Linux and macOS, and attaches them to a GitHub release with that version's section as its description (see [`release.yml`](.github/workflows/release.yml)). The workflow refuses to release if the tag doesn't match the version, or the release notes have no section for it. Push the tag rather than making the release on GitHub, which would leave the workflow nothing to create.

## License

[MIT](LICENSE)
