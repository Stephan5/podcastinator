package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Stephan5/podcastinator/internal/feedcsv"
	"github.com/Stephan5/podcastinator/internal/feedrss"
	"github.com/Stephan5/podcastinator/internal/hosting"
	"github.com/Stephan5/podcastinator/internal/localcopy"
	"github.com/Stephan5/podcastinator/internal/s3util"
	"github.com/Stephan5/podcastinator/internal/site"
	"github.com/Stephan5/podcastinator/internal/urlutil"
	"github.com/spf13/cobra"
)

func newAudioCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "audio",
		GroupID: "host",
		Short:   "Upload, prune and download episode audio",
		Long: `Moves a feed's episode audio in and out of the bucket in hosting.json.

These need AWS credentials that can write audio to the bucket, unlike publish,
which only writes feeds and cover art.`,
	}
	cmd.AddCommand(newAudioUploadCmd(), newAudioPruneCmd(), newAudioDownloadCmd())
	return cmd
}

func newAudioUploadCmd() *cobra.Command {
	var (
		verbose   bool
		archiving archiveFlags
	)
	cmd := &cobra.Command{
		Use:   "upload <feed>",
		Short: "Copy a feed's episodes into the bucket and point its CSV at them",
		Long: `Uploads each episode in <feed>/feed.csv to <prefix>/<feed>/ in the bucket,
named NNN-slugified-title.ext, and rewrites the CSV with the new URLs, which
are under public_url from hosting.json.

  - already at its destination: skipped
  - at its destination, but by its S3 URL: pointed at its public URL
  - elsewhere in its own folder in the bucket: moved, unless another
    episode's audio is at its destination
  - in another feed's folder in the bucket: copied, so that feed keeps it
  - a remote http(s) URL: downloaded and uploaded, unless already uploaded
  - a local file:// URL (relative to the feed directory): uploaded

Episodes keep their GUIDs, so subscribers don't see moved episodes as new.
The CSV is saved after each episode, so a failed run can be resumed by
running it again. Run build afterwards.

With an archive.json in the feed directory, or --archive <dir>, it keeps a
copy of each episode it downloads or uploads from a local file, in
<dir>/<feed>/items/ under its name in the bucket: each is downloaded there
first, then uploaded from there. It copies the feed's files alongside and
writes local.csv, as audio download does, so audio download --sync can
bring the archive up to date later. Episodes already in the bucket aren't
downloaded again; audio download --sync fetches those. --no-archive skips
archiving for one run.

Prints a line for each episode it uploads, moves or repoints; --verbose also
prints the bucket and every episode's source and destination, including those
already in place.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			feedDirAbs, err := resolveFeedDir()
			if err != nil {
				return err
			}
			host, err := resolveHosting(feedDirAbs)
			if err != nil {
				return err
			}
			f, err := loadFeed(feedDirAbs, args[0])
			if err != nil {
				return err
			}
			arch, err := resolveArchiver(feedDirAbs, archiving)
			if err != nil {
				return err
			}
			updated, err := runAudioUpload(cmd.Context(), f, host, arch, verbose)
			if err != nil {
				return err
			}
			if updated > 0 {
				fmt.Printf("Run podcastinator build %s next.\n", f.slug)
			}
			return nil
		},
	}
	cmd.Flags().BoolVarP(&verbose, "verbose", "v", false, "Print every episode, including those already in the bucket")
	archiving.register(cmd)
	return cmd
}

// runAudioUpload uploads f's audio to the bucket and returns how many episodes'
// URLs it changed in feed.csv. It prints a line for each episode it does
// something with; verbose prints every episode in full. With an archiver,
// each episode it downloads or uploads from a local file is kept in the
// archive too.
func runAudioUpload(ctx context.Context, f feed, host *hosting.Config, arch *archiver, verbose bool) (int, error) {
	bucket, region := host.Bucket, host.Region
	keyRoot := host.KeyRoot(f.slug)
	baseHTTPDst := host.BaseURL() + "/" + keyRoot

	archiveDir, err := arch.feedDir(f.slug)
	if err != nil {
		return 0, err
	}
	itemsDir := ""
	if archiveDir != "" {
		itemsDir = filepath.Join(archiveDir, "items")
		if err := os.MkdirAll(itemsDir, 0755); err != nil {
			return 0, fmt.Errorf("create archive folder: %w", err)
		}
	}
	archived := 0

	// Fix each episode's GUID before its URL changes.
	if assigned, err := ensureGUIDs(f); err != nil {
		return 0, err
	} else if assigned > 0 {
		fmt.Printf("%s: gave %d episode(s) a GUID in %s\n", f.slug, assigned, csvFilename)
	}
	records, err := f.records()
	if err != nil {
		return 0, fmt.Errorf("read CSV: %w", err)
	}

	itemCount := len(records)
	names, err := episodeFilenames(records)
	if err != nil {
		return 0, err
	}

	if verbose {
		fmt.Printf("Feed:          %q\n", f.slug)
		fmt.Printf("Bucket:        %q\n", bucket)
		fmt.Printf("Region:        %q\n", region)
		fmt.Printf("Key root:      %q\n", keyRoot)
		if archiveDir != "" {
			fmt.Printf("Archive:       %q\n", archiveDir)
		}
		fmt.Printf("Episodes:      %d\n\n", itemCount)
	}

	s3Client, err := s3util.New(ctx, region)
	if err != nil {
		return 0, err
	}

	updated := 0
	for i, rec := range records {
		num := i + 1
		srcURL := rec.URL
		dstFilename := names[i]
		ext := filepath.Ext(dstFilename)
		dstKey := keyRoot + dstFilename
		httpDstURL, _ := urlutil.Encode(baseHTTPDst + dstFilename)
		s3DstURL := "s3://" + bucket + "/" + dstKey

		if verbose {
			fmt.Printf("Item %d: %q\n", num, rec.Title)
			fmt.Printf("  Src URL: %q\n", srcURL)
			fmt.Printf("  Dst URL: %q\n", httpDstURL)
			fmt.Printf("  Dst S3:  %q\n", s3DstURL)
			fmt.Printf("  File:    %q\n", dstFilename)
		}
		// action says what's being done with the episode: under its details
		// when verbose, else on a line of its own.
		action := func(what string) {
			if verbose {
				fmt.Printf("  → %s\n", what)
			} else {
				fmt.Printf("%s: episode %d, %q: %s\n", f.slug, num, rec.Title, what)
			}
		}

		encodedSrc, _ := urlutil.Encode(srcURL)

		var newURL string
		srcKey, inBucket := host.KeyForURL(srcURL)

		switch {
		case encodedSrc == httpDstURL:
			if verbose {
				fmt.Println("  → already at its destination, skipping")
			}
			newURL = encodedSrc

		case inBucket && srcKey == dstKey:
			// Uploaded when audio was served from its S3 URL.
			action("already in the bucket, pointing at its public URL")
			if err := s3util.ValidateURL(httpDstURL); err != nil {
				return 0, fmt.Errorf("validate public URL %s: %w", httpDstURL, err)
			}
			newURL = httpDstURL

		case inBucket:
			// Another feed's episode stays where it is, so that feed keeps it.
			ownFolder := strings.HasPrefix(srcKey, keyRoot)
			if ownFolder {
				action("already in the bucket, moving it to its destination")
			} else {
				action("in another feed's folder in the bucket, copying it to its destination")
			}
			if err := s3util.ValidateURL(encodedSrc); err != nil {
				return 0, fmt.Errorf("validate src URL %s: %w", encodedSrc, err)
			}
			// Another episode can have the name this one is moving to, as when
			// two share a title and one is added before them: copying over it
			// would lose its audio.
			taken, err := holdsOtherAudio(ctx, s3Client, bucket, srcKey, dstKey)
			if err != nil {
				return 0, err
			}
			transfer := s3Client.Copy
			if ownFolder {
				transfer = s3Client.Move
			}
			if taken {
				fmt.Printf("  Warning: %s holds other audio, so this episode stays at its original URL. "+
					"Run audio upload again once that episode has moved.\n", dstFilename)
				newURL = encodedSrc
			} else if err := transfer(ctx, bucket, srcKey, bucket, dstKey); err != nil {
				fmt.Printf("  Warning: %v. Keeping its original URL.\n", err)
				newURL = encodedSrc
			} else {
				if err := s3util.ValidateURL(httpDstURL); err != nil {
					return 0, fmt.Errorf("validate dst URL after move: %w", err)
				}
				newURL = httpDstURL
			}

		case isHTTPURL(srcURL):
			srcSize, err := s3util.HeadSize(encodedSrc)
			if err != nil {
				return 0, fmt.Errorf("validate src URL %s: %w", encodedSrc, err)
			}
			dstSize, err := s3Client.Size(ctx, bucket, dstKey)
			if err != nil {
				return 0, err
			}
			// Uploaded by an earlier run that stopped before rewriting the CSV.
			uploaded := dstSize > 0 && (srcSize < 0 || srcSize == dstSize)
			if itemsDir != "" {
				localPath := filepath.Join(itemsDir, dstFilename)
				inArchive := haveFile(localPath, srcSize)
				switch {
				case uploaded && inArchive:
					action("already uploaded to S3 and archived by an earlier run, pointing at it")
				case uploaded:
					action("already uploaded to S3 by an earlier run, downloading it to the archive")
				case inArchive:
					action("already in the archive, uploading it to S3")
				default:
					action("downloading to the archive and uploading to S3")
				}
				if !inArchive {
					if err := downloadFileRetrying(encodedSrc, localPath); err != nil {
						return 0, fmt.Errorf("download item %d to the archive: %w", num, err)
					}
					archived++
				}
				if !uploaded {
					if err := uploadFileRetrying(ctx, s3Client, localPath, bucket, dstKey, audioContentType(ext)); err != nil {
						return 0, fmt.Errorf("upload item %d: %w", num, err)
					}
				}
			} else if uploaded {
				action("already uploaded to S3 by an earlier run, pointing at it")
			} else {
				action("downloading and uploading to S3")
				if err := s3Client.DownloadAndUpload(ctx, encodedSrc, bucket, dstKey, audioContentType(ext)); err != nil {
					return 0, fmt.Errorf("download+upload item %d: %w", num, err)
				}
			}
			if err := s3util.ValidateURL(httpDstURL); err != nil {
				return 0, fmt.Errorf("validate dst URL after upload: %w", err)
			}
			newURL = httpDstURL

		case strings.HasPrefix(srcURL, "file://"):
			localPath := strings.TrimPrefix(srcURL, "file://")
			if !filepath.IsAbs(localPath) {
				localPath = filepath.Join(f.dir, localPath)
			}
			if itemsDir != "" {
				action("uploading the local file to S3 and copying it to the archive")
				copied, err := archiveLocalFile(localPath, filepath.Join(itemsDir, dstFilename))
				if err != nil {
					return 0, fmt.Errorf("item %d: copy to the archive: %w", num, err)
				}
				if copied {
					archived++
				}
			} else {
				action("uploading the local file to S3")
			}
			if err := uploadFileRetrying(ctx, s3Client, localPath, bucket, dstKey, audioContentType(ext)); err != nil {
				return 0, err
			}
			if err := s3util.ValidateURL(httpDstURL); err != nil {
				return 0, fmt.Errorf("validate dst URL after upload: %w", err)
			}
			newURL = httpDstURL

		default:
			return 0, fmt.Errorf("item %d: unknown URL scheme: %q", num, srcURL)
		}

		if verbose {
			fmt.Printf("  → New URL: %q\n\n", newURL)
		}
		if newURL == srcURL {
			continue
		}
		updated++
		// Saved after every episode, so a run that fails partway keeps what it uploaded.
		records[i].URL = newURL
		if err := feedcsv.Write(f.csvPath(), f.cfg.DelimiterRune(), records); err != nil {
			return 0, fmt.Errorf("write updated CSV: %w", err)
		}
	}

	for _, rec := range records {
		if isHTTPURL(rec.URL) && !strings.HasPrefix(rec.URL, baseHTTPDst) {
			fmt.Printf("Warning: %s: not fully self-hosted: %q\n", f.slug, rec.URL)
		}
	}

	if updated == 0 {
		fmt.Printf("%s: nothing to upload\n", f.slug)
	} else {
		fmt.Printf("%s: updated %d episode(s) in %s\n", f.slug, updated, csvFilename)
	}
	if archiveDir != "" {
		if err := finishArchive(f, arch, archiveDir, records, archived); err != nil {
			return updated, err
		}
	}
	return updated, nil
}

// finishArchive writes the archive's copy of the feed's files and local.csv,
// and says how many episodes it archived and how many it's missing.
func finishArchive(f feed, arch *archiver, archiveDir string, records []feedcsv.Record, archived int) error {
	if err := writeLocalCopy(f, archiveDir, records); err != nil {
		return fmt.Errorf("archive: %w", err)
	}
	if archived > 0 {
		fmt.Printf("%s: archived %d episode(s) to %s\n", f.slug, archived, archiveDir)
	}
	names, err := episodeFilenames(records)
	if err != nil {
		return err
	}
	missing := 0
	for _, name := range names {
		if !haveFile(filepath.Join(archiveDir, "items", name), -1) {
			missing++
		}
	}
	if missing > 0 {
		fmt.Printf("%s: %d episode(s) aren't in the archive; podcastinator audio download %s %s --sync fetches them\n",
			f.slug, missing, f.slug, arch.shown)
	}
	return nil
}

// holdsOtherAudio reports whether dstKey is an object that isn't a copy of
// srcKey, by ETag. A copy is left by an earlier move that stopped before
// deleting the original.
func holdsOtherAudio(ctx context.Context, client *s3util.Client, bucket, srcKey, dstKey string) (bool, error) {
	dstETag, err := client.ETag(ctx, bucket, dstKey)
	if err != nil || dstETag == "" {
		return false, err
	}
	srcETag, err := client.ETag(ctx, bucket, srcKey)
	return srcETag != dstETag, err
}

// haveFile reports whether path is a file of size bytes, or when size is
// unknown (-1), a file that isn't empty.
func haveFile(path string, size int64) bool {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	if size < 0 {
		return info.Size() > 0
	}
	return info.Size() == size
}

// archiveLocalFile copies src to dst unless dst is src or already a copy
// of it, by size, and reports whether it copied it.
func archiveLocalFile(src, dst string) (bool, error) {
	srcInfo, err := os.Stat(src)
	if err != nil {
		return false, err
	}
	if dstInfo, err := os.Stat(dst); err == nil && (os.SameFile(srcInfo, dstInfo) || dstInfo.Size() == srcInfo.Size()) {
		return false, nil
	}
	part := dst + partSuffix
	if err := copyFile(src, part); err != nil {
		os.Remove(part)
		return false, err
	}
	return true, os.Rename(part, dst)
}

// uploadAttempts is how many times uploadFileRetrying tries.
const uploadAttempts = 3

// uploadFileRetrying is uploadFile, tried up to three times.
func uploadFileRetrying(ctx context.Context, client *s3util.Client, path, bucket, key, contentType string) error {
	var err error
	for attempt := 1; attempt <= uploadAttempts; attempt++ {
		if attempt > 1 {
			wait := time.Duration(attempt-1) * 5 * time.Second
			fmt.Printf("  Warning: %v. Retrying in %s.\n", err, wait)
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(wait):
			}
		}
		if err = uploadFile(ctx, client, path, bucket, key, contentType); err == nil {
			return nil
		}
		if _, statErr := os.Stat(path); statErr != nil {
			return err
		}
	}
	return err
}

func uploadFile(ctx context.Context, client *s3util.Client, path, bucket, key, contentType string) error {
	file, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("open local file %q: %w", path, err)
	}
	defer file.Close()
	if err := client.UploadReader(ctx, bucket, key, contentType, file); err != nil {
		return fmt.Errorf("upload local file %q: %w", path, err)
	}
	return nil
}

func newAudioPruneCmd() *cobra.Command {
	var (
		del           bool
		failOnOrphans bool
	)

	cmd := &cobra.Command{
		Use:   "prune <feed>",
		Short: "Find audio in the bucket that the feed's CSV no longer points at",
		Long: `Compares the objects under <prefix>/<feed>/ in the bucket with the URLs in
<feed>/feed.csv and lists the ones nothing points at. feed.xml and image.jpg
are never listed. Only reports unless --delete is passed.

Exits 2 when orphans are found and --fail-on-orphans is set.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			feedDirAbs, err := resolveFeedDir()
			if err != nil {
				return err
			}
			host, err := resolveHosting(feedDirAbs)
			if err != nil {
				return err
			}
			f, err := loadFeed(feedDirAbs, args[0])
			if err != nil {
				return err
			}
			return runAudioPrune(cmd.Context(), f, host, del, failOnOrphans)
		},
	}

	cmd.Flags().BoolVar(&del, "delete", false, "Delete the orphaned objects")
	cmd.Flags().BoolVar(&failOnOrphans, "fail-on-orphans", false, "Exit with code 2 if orphans are found")
	return cmd
}

func runAudioPrune(ctx context.Context, f feed, host *hosting.Config, del, failOnOrphans bool) error {
	bucket := host.Bucket
	keyRoot := host.KeyRoot(f.slug)

	fmt.Printf("Feed:        %q\n", f.slug)
	fmt.Printf("Bucket:      %q\n", bucket)
	fmt.Printf("Key root:    %q\n", keyRoot)
	fmt.Printf("Delete:      %v\n\n", del)

	records, err := f.records()
	if err != nil {
		return fmt.Errorf("read CSV: %w", err)
	}

	// Not episodes, but publish puts them there.
	notAudio := append([]string{site.ThumbFile}, hosting.PublishedFiles...)
	referenced := map[string]bool{}
	for _, file := range notAudio {
		referenced[keyRoot+file] = true
	}
	for _, rec := range records {
		if rec.URL == "" {
			continue
		}
		if key, ok := host.KeyForURL(rec.URL); ok && strings.HasPrefix(key, keyRoot) {
			referenced[key] = true
		}
	}
	fmt.Printf("Referenced keys in CSV: %d\n", len(referenced)-len(notAudio))

	s3Client, err := s3util.New(ctx, host.Region)
	if err != nil {
		return err
	}
	remoteKeys, err := s3Client.List(ctx, bucket, keyRoot)
	if err != nil {
		return err
	}
	sort.Strings(remoteKeys)
	fmt.Printf("Remote keys in S3: %d\n", len(remoteKeys))

	var orphans []string
	for _, key := range remoteKeys {
		if !referenced[key] {
			orphans = append(orphans, key)
		}
	}
	if len(orphans) == 0 {
		fmt.Println("\nNo orphaned self-hosted files found.")
		return nil
	}

	fmt.Printf("\nFound %d orphaned self-hosted file(s):\n", len(orphans))
	for _, key := range orphans {
		fmt.Printf("  ORPHAN s3://%s/%s\n", bucket, key)
	}

	if del {
		fmt.Println("\nDeleting orphaned self-hosted file(s)...")
		for _, key := range orphans {
			fmt.Printf("  DELETE s3://%s/%s\n", bucket, key)
			if err := s3Client.Delete(ctx, bucket, key); err != nil {
				return fmt.Errorf("delete s3://%s/%s: %w", bucket, key, err)
			}
		}
	}

	if failOnOrphans {
		os.Exit(2)
	}
	return nil
}

func newAudioDownloadCmd() *cobra.Command {
	var (
		sync bool
		opts syncOptions
	)
	cmd := &cobra.Command{
		Use:   "download <feed> <dir>",
		Short: "Download a feed's episodes for safekeeping",
		Long: `Downloads every episode in <feed>/feed.csv to <dir>/<feed>/items/, copies the
feed's files alongside, and writes a local.csv pointing at the downloads with
file://items/<filename> URLs. Each file is named as audio upload names it in
the bucket, NNN-slugified-title.ext, whatever its URL is called.

  <dir>/<feed>/
    items/        the episodes
    feed.csv      the feed's files, copied
    local.csv     feed.csv with file:// URLs

--sync brings an earlier download up to date instead of downloading it all
again. It asks each episode's URL for its size (--concurrency at once), then
finds each episode among the files already in items/, renaming any whose name
has changed since:

  padding     the same number and title, padded differently (7-x.mp3)
  renumbered  the same title under another number
  title       the same title without an episode number at its start, or an
              -audio suffix (157-x.m4a for 157-156-x.m4a)
  size        the same size, to the byte, as the episode

A match is only taken when it's the only one. It then downloads the episodes
it didn't find, and any whose size differs from its URL's, and lists files no
episode matched, leaving them alone unless given --delete. --delete stops
before changing anything if it would delete more files than it keeps, as a
truncated feed.csv would; --force deletes them anyway. --dry-run reports what
it would do.

Doesn't need the bucket or AWS credentials.`,
		Example: `  podcastinator audio download example-show ./archive
  podcastinator audio download example-show ./archive --sync --dry-run
  podcastinator audio download example-show ./archive --sync --delete`,
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !sync && (opts.dryRun || opts.delete || opts.force) {
				return fmt.Errorf("--dry-run, --delete and --force need --sync")
			}
			if opts.force && !opts.delete {
				return fmt.Errorf("--force needs --delete")
			}
			if opts.concurrency < 1 {
				return fmt.Errorf("--concurrency must be at least 1, got %d", opts.concurrency)
			}
			feedDirAbs, err := resolveFeedDir()
			if err != nil {
				return err
			}
			f, err := loadFeed(feedDirAbs, args[0])
			if err != nil {
				return err
			}
			if sync {
				return runAudioSync(f, args[1], opts)
			}
			return runAudioDownload(f, args[1])
		},
	}
	cmd.Flags().BoolVar(&sync, "sync", false, "Bring an earlier download up to date, renaming and downloading only what's needed")
	cmd.Flags().BoolVar(&opts.dryRun, "dry-run", false, "With --sync, report what would change without changing anything")
	cmd.Flags().BoolVar(&opts.delete, "delete", false, "With --sync, delete files in items/ that no episode in the feed matched")
	cmd.Flags().BoolVar(&opts.force, "force", false, "With --delete, delete even when that's more files than it keeps")
	cmd.Flags().IntVar(&opts.concurrency, "concurrency", feedrss.DefaultConcurrency, "With --sync, size requests to make at once")
	return cmd
}

// downloadDirs returns <outputDir>/<slug> and its items directory, creating
// them unless dryRun.
func downloadDirs(f feed, outputDir string, dryRun bool) (string, string, error) {
	outputDirAbs, err := filepath.Abs(outputDir)
	if err != nil {
		return "", "", err
	}
	if _, err := os.Stat(outputDirAbs); err != nil {
		return "", "", fmt.Errorf("output directory %q not found", outputDirAbs)
	}
	dstDir := filepath.Join(outputDirAbs, f.slug)
	mediaDir := filepath.Join(dstDir, "items")
	if !dryRun {
		if err := os.MkdirAll(mediaDir, 0755); err != nil {
			return "", "", fmt.Errorf("create media dir: %w", err)
		}
	}
	return dstDir, mediaDir, nil
}

// episodeFilenames are the names episodes get in the bucket and in a
// download: the episode's number, padded to the width of the last, and its
// slugified title, with its URL's extension (001-episode-title.mp3). The
// number makes each unique, whatever the URLs are called.
func episodeFilenames(records []feedcsv.Record) ([]string, error) {
	width := len(strconv.Itoa(len(records)))
	names := make([]string, len(records))
	for i, rec := range records {
		filename := filepath.Base(urlutil.StripQuery(rec.URL))
		ext := filepath.Ext(filename)
		if !isSupportedAudioExt(ext) {
			return nil, fmt.Errorf("item %d (%q): unsupported extension %q in %q", i+1, rec.Title, ext, filename)
		}
		names[i] = urlutil.Slugify(fmt.Sprintf("%0*d-%s", width, i+1, rec.Title)) + ext
	}
	return names, nil
}

func runAudioDownload(f feed, outputDir string) error {
	dstDir, mediaDir, err := downloadDirs(f, outputDir, false)
	if err != nil {
		return err
	}

	fmt.Printf("Feed:        %q\n", f.slug)
	fmt.Printf("Output dir:  %q\n", dstDir)
	fmt.Printf("Media dir:   %q\n\n", mediaDir)

	records, err := f.records()
	if err != nil {
		return fmt.Errorf("read CSV: %w", err)
	}

	names, err := episodeFilenames(records)
	if err != nil {
		return err
	}
	for i, rec := range records {
		filename := names[i]

		encodedURL, _ := urlutil.Encode(rec.URL)
		fmt.Printf("Item %d: %q\n  Downloading from: %s\n", i+1, rec.Title, encodedURL)

		dstPath := filepath.Join(mediaDir, filename)
		if err := downloadFile(encodedURL, dstPath); err != nil {
			return fmt.Errorf("download item %d (%q): %w", i+1, rec.Title, err)
		}
		fmt.Printf("  Saved to: %q → local URL: %q\n\n", dstPath, "file://items/"+filename)
	}

	if err := writeLocalCopy(f, dstDir, records); err != nil {
		return err
	}
	fmt.Printf("Downloaded %d episodes to %s\n", len(records), dstDir)
	return nil
}

// writeLocalCopy copies the feed's files to dstDir and writes local.csv,
// with each episode's URL pointing at its file in items/.
func writeLocalCopy(f feed, dstDir string, records []feedcsv.Record) error {
	entries, err := os.ReadDir(f.dir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		if err := copyFile(filepath.Join(f.dir, entry.Name()), filepath.Join(dstDir, entry.Name())); err != nil {
			fmt.Printf("Warning: could not copy %q: %v\n", entry.Name(), err)
		}
	}
	names, err := episodeFilenames(records)
	if err != nil {
		return err
	}
	localRecords := make([]feedcsv.Record, len(records))
	for i, rec := range records {
		rec.URL = "file://items/" + names[i]
		localRecords[i] = rec
	}
	if err := feedcsv.Write(filepath.Join(dstDir, "local.csv"), f.cfg.DelimiterRune(), localRecords); err != nil {
		return fmt.Errorf("write local.csv: %w", err)
	}
	return nil
}

// syncOptions are audio download --sync's options.
type syncOptions struct {
	concurrency int
	dryRun      bool
	// delete deletes files no episode matched; force does so even when
	// they outnumber the files kept.
	delete bool
	force  bool
}

// runAudioSync brings the download of f in outputDir up to date: renames
// files whose names have changed, downloads what's missing or a different
// size, and lists files no episode matched, or with delete deletes them. It
// prints a line for each episode or file it does something with.
func runAudioSync(f feed, outputDir string, opts syncOptions) error {
	dryRun := opts.dryRun
	dstDir, mediaDir, err := downloadDirs(f, outputDir, dryRun)
	if err != nil {
		return err
	}
	if _, err := os.Stat(mediaDir); os.IsNotExist(err) || isEmptyDir(mediaDir) {
		// <dir> is the folder holding each feed's folder: given the feed's
		// own folder, sync would find nothing and download it all again.
		if filepath.Base(filepath.Dir(dstDir)) == f.slug {
			return fmt.Errorf("%s: nothing at %s; <dir> is the folder holding %s/, so try %s",
				f.slug, mediaDir, f.slug, filepath.Dir(filepath.Dir(dstDir)))
		}
		fmt.Printf("%s: no earlier download at %s, so every episode will be downloaded\n", f.slug, mediaDir)
	}
	records, err := f.records()
	if err != nil {
		return fmt.Errorf("read CSV: %w", err)
	}

	type episode struct {
		num   int
		title string
		name  string
		url   string
		size  int64
	}
	names, err := episodeFilenames(records)
	if err != nil {
		return err
	}
	var episodes []episode
	for i, rec := range records {
		name := names[i]
		encodedURL, _ := urlutil.Encode(rec.URL)
		episodes = append(episodes, episode{num: i + 1, title: rec.Title, name: name, url: encodedURL, size: -1})
	}

	// Each episode's size at its URL, to match by and to check against.
	urls := make([]string, len(episodes))
	for i, ep := range episodes {
		urls[i] = ep.url
	}
	sizes, sizeErrs := headSizes(urls, opts.concurrency)
	for i := range episodes {
		episodes[i].size = sizes[i]
		if sizeErrs[i] != nil {
			fmt.Printf("%s: episode %d, %q: couldn't get its size: %v\n", f.slug, episodes[i].num, episodes[i].title, sizeErrs[i])
		}
	}

	haves, err := localFiles(mediaDir)
	if err != nil {
		return err
	}
	wants := make([]localcopy.File, len(episodes))
	for i, ep := range episodes {
		wants[i] = localcopy.File{Name: ep.name, Size: ep.size}
	}
	matches, extras := localcopy.Find(wants, haves)
	// A truncated or emptied feed.csv would leave most files unmatched:
	// stop before changing anything rather than delete them.
	if kept := len(haves) - len(extras); opts.delete && !opts.force && len(extras) > kept {
		for _, name := range extras {
			fmt.Printf("%s: %s isn't in the feed\n", f.slug, name)
		}
		return fmt.Errorf("%s: --delete would delete %d files and keep %d; check feed.csv, then pass --force to delete them anyway",
			f.slug, len(extras), kept)
	}
	localSize := map[string]int64{}
	for _, h := range haves {
		localSize[h.Name] = h.Size
	}

	would := ""
	if dryRun {
		would = "would "
	}
	var renamed, downloaded int
	var failed []string
	for _, ep := range episodes {
		prefix := fmt.Sprintf("%s: episode %d, %q", f.slug, ep.num, ep.title)
		dst := filepath.Join(mediaDir, ep.name)
		m, found := matches[ep.name]
		if found && m.How != localcopy.Exact {
			fmt.Printf("%s: %srename %s to %s (%s)\n", prefix, would, m.Have, ep.name, m.How)
			if !dryRun {
				if _, err := os.Stat(dst); err == nil {
					fmt.Printf("%s: %s is already there, left %s alone\n", prefix, ep.name, m.Have)
					failed = append(failed, ep.name)
					continue
				}
				if err := os.Rename(filepath.Join(mediaDir, m.Have), dst); err != nil {
					fmt.Printf("%s: rename failed: %v\n", prefix, err)
					failed = append(failed, ep.name)
					continue
				}
			}
			renamed++
		}

		var why string
		switch {
		case !found:
			why = "not in items/"
		case ep.size >= 0 && localSize[m.Have] != ep.size:
			why = fmt.Sprintf("%d bytes here, %d at its URL", localSize[m.Have], ep.size)
		default:
			continue
		}
		fmt.Printf("%s: %sdownload, %s\n", prefix, would, why)
		if dryRun {
			downloaded++
			continue
		}
		if err := downloadFileRetrying(ep.url, dst); err != nil {
			fmt.Printf("%s: download failed: %v\n", prefix, err)
			failed = append(failed, ep.name)
			continue
		}
		downloaded++
	}
	deleted := 0
	for _, name := range extras {
		switch {
		case !opts.delete:
			fmt.Printf("%s: %s isn't in the feed, left alone\n", f.slug, name)
		case dryRun:
			fmt.Printf("%s: would delete %s, not in the feed\n", f.slug, name)
			deleted++
		default:
			if err := os.Remove(filepath.Join(mediaDir, name)); err != nil {
				fmt.Printf("%s: delete %s failed: %v\n", f.slug, name, err)
				failed = append(failed, name)
				continue
			}
			fmt.Printf("%s: deleted %s, not in the feed\n", f.slug, name)
			deleted++
		}
	}

	if !dryRun {
		if err := writeLocalCopy(f, dstDir, records); err != nil {
			return err
		}
	}

	renamedFmt, downloadedFmt, deletedFmt := "%d renamed", "%d downloaded", "%d deleted"
	if dryRun {
		renamedFmt, downloadedFmt, deletedFmt = "%d to rename", "%d to download", "%d to delete"
	}
	var parts []string
	if renamed > 0 {
		parts = append(parts, fmt.Sprintf(renamedFmt, renamed))
	}
	if downloaded > 0 {
		parts = append(parts, fmt.Sprintf(downloadedFmt, downloaded))
	}
	if deleted > 0 {
		parts = append(parts, fmt.Sprintf(deletedFmt, deleted))
	}
	if left := len(extras) - deleted; left > 0 && !opts.delete {
		parts = append(parts, fmt.Sprintf("%d not in the feed", left))
	}
	if len(parts) == 0 {
		fmt.Printf("%s: up to date (%d episodes)\n", f.slug, len(episodes))
	} else {
		fmt.Printf("%s: %s (%d episodes)\n", f.slug, strings.Join(parts, ", "), len(episodes))
	}
	if len(failed) > 0 {
		return fmt.Errorf("%s: %d file(s) failed; run it again to retry", f.slug, len(failed))
	}
	return nil
}

// isEmptyDir reports whether dir holds no files but dotfiles.
func isEmptyDir(dir string) bool {
	files, err := localFiles(dir)
	return err == nil && len(files) == 0
}

// localFiles lists the files in dir with their sizes, leaving out dotfiles
// and partial downloads. A dir that doesn't exist has none.
func localFiles(dir string) ([]localcopy.File, error) {
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var files []localcopy.File
	for _, e := range entries {
		name := e.Name()
		if !e.Type().IsRegular() || strings.HasPrefix(name, ".") || strings.HasSuffix(name, partSuffix) {
			continue
		}
		info, err := e.Info()
		if err != nil {
			return nil, err
		}
		files = append(files, localcopy.File{Name: name, Size: info.Size()})
	}
	return files, nil
}

// headSizes asks each URL for its size, concurrency at once. A URL that
// fails, or gives no Content-Length, gets -1.
func headSizes(urls []string, concurrency int) ([]int64, []error) {
	sizes := make([]int64, len(urls))
	errs := make([]error, len(urls))
	jobs := make(chan int)
	var wg sync.WaitGroup
	for w := 0; w < concurrency; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				sizes[i], errs[i] = s3util.HeadSize(urls[i])
				if errs[i] != nil {
					sizes[i] = -1
				}
			}
		}()
	}
	for i := range urls {
		jobs <- i
	}
	close(jobs)
	wg.Wait()
	return sizes, errs
}

// partSuffix marks a download in progress, renamed into place when complete
// so a failed download never replaces a good file.
const partSuffix = ".part"

// downloadFileRetrying is downloadFile, tried up to three times.
func downloadFileRetrying(url, dstPath string) error {
	var err error
	for attempt := 1; attempt <= 3; attempt++ {
		if err = downloadFile(url, dstPath); err == nil {
			return nil
		}
		if attempt < 3 {
			time.Sleep(time.Duration(attempt) * 2 * time.Second)
		}
	}
	return err
}

func downloadFile(url, dstPath string) error {
	// No client timeout: episodes can be large and slow to download.
	resp, err := http.Get(url) //nolint:noctx
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	part := dstPath + partSuffix
	out, err := os.Create(part)
	if err != nil {
		return err
	}
	n, err := io.Copy(out, resp.Body)
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	if err == nil && resp.ContentLength >= 0 && n != resp.ContentLength {
		err = fmt.Errorf("got %d of %d bytes", n, resp.ContentLength)
	}
	if err != nil {
		os.Remove(part)
		return err
	}
	return os.Rename(part, dstPath)
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	return err
}
