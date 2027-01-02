// Package links downloads an audio file from a link: a direct one, or the one
// of a page, through yt-dlp when the user has installed it.
package links

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	maxBytes   = 500 << 20 // a long concert in FLAC
	maxTime    = 15 * time.Minute
	maxLink    = 2048
	maxNameLen = 120 // bytes, without the extension
	pageTool   = "yt-dlp"
)

var (
	errLocal   = errors.New("links to this computer or the local network are refused")
	errTooBig  = fmt.Errorf("file too big (over %d MB)", maxBytes>>20)
	errNotFile = errors.New("this link is a page, not an audio file: install yt-dlp to add from a page")
	errFormat  = errors.New("only MP3, FLAC and WAV files can be added from a direct link")
	errType    = errors.New("only MP3, FLAC and WAV files can be added")
	errSound   = errors.New("this file is not a readable audio file")
)

// audioTypes gives the extension of the formats a backing track can have.
var audioTypes = map[string]string{
	"audio/mpeg": ".mp3", "audio/mp3": ".mp3",
	"audio/flac": ".flac", "audio/x-flac": ".flac",
	"audio/wav": ".wav", "audio/x-wav": ".wav", "audio/wave": ".wav", "audio/vnd.wave": ".wav",
}

// Downloader downloads audio files.
type Downloader struct {
	allow    func(netip.Addr) bool
	lookPath func(string) (string, error)
	maxBytes int64
}

// New returns a Downloader for public addresses.
func New() *Downloader {
	return &Downloader{allow: public, lookPath: exec.LookPath, maxBytes: maxBytes}
}

// Pages tells whether the link of a page is accepted.
func (d *Downloader) Pages() bool {
	_, err := d.lookPath(pageTool)
	return err == nil
}

// Check refuses what cannot be a link to download.
func Check(link string) error {
	u, err := url.Parse(link)
	if err != nil || len(link) > maxLink || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return errors.New("not a link: it must start with http:// or https://")
	}
	if u.User != nil {
		return errors.New("a link with a password is refused")
	}
	return nil
}

// notPublic are the special ranges netip has no method for.
var notPublic = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"), netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("240.0.0.0/4"), netip.MustParsePrefix("64:ff9b::/96"),
	netip.MustParsePrefix("2002::/16"),
}

func public(a netip.Addr) bool {
	if !a.IsGlobalUnicast() || a.IsPrivate() {
		return false
	}
	for _, p := range notPublic {
		if p.Contains(a) {
			return false
		}
	}
	return true
}

// client checks each address it connects to, so also those of redirects.
func (d *Downloader) client() *http.Client {
	dialer := &net.Dialer{Timeout: 10 * time.Second, Control: func(_, address string, _ syscall.RawConn) error {
		ap, err := netip.ParseAddrPort(address)
		if err != nil {
			return err
		}
		if !d.allow(ap.Addr().Unmap()) {
			return errLocal
		}
		return nil
	}}
	return &http.Client{
		// No proxy: the address checked would be its own.
		Transport: &http.Transport{DialContext: dialer.DialContext, ForceAttemptHTTP2: true, DisableKeepAlives: true,
			TLSHandshakeTimeout: 10 * time.Second, ResponseHeaderTimeout: 30 * time.Second},
		CheckRedirect: func(r *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return errors.New("too many redirects")
			}
			return Check(r.URL.String())
		},
	}
}

// Get downloads the audio of a link into dir, an empty folder, and returns
// the file and the name to give it. progress receives the percentage.
func (d *Downloader) Get(ctx context.Context, link, dir string, progress func(int)) (file, name string, err error) {
	if err := Check(link); err != nil {
		return "", "", err
	}
	ctx, cancel := context.WithTimeoutCause(ctx, maxTime, errors.New("the download takes too long"))
	defer cancel()
	defer func() {
		if err != nil && ctx.Err() != nil {
			err = context.Cause(ctx)
		}
	}()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
	if err != nil {
		return "", "", err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; JamCapture)")
	resp, err := d.client().Do(req)
	if errors.Is(err, errLocal) {
		return "", "", errLocal
	}
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err // without the link
		}
		return "", "", fmt.Errorf("cannot open the link: %w", err)
	}
	defer resp.Body.Close()

	name, ext, isFile := describe(resp)
	switch {
	case isFile && resp.StatusCode == http.StatusOK && ext != "":
		file, err = d.save(resp, filepath.Join(dir, "track"+ext), progress)
	case isFile && resp.StatusCode == http.StatusOK:
		err = errFormat
	case d.Pages():
		// Also on an error: some sites only answer to a browser.
		resp.Body.Close()
		file, err = d.page(ctx, link, dir, progress)
		name = strings.TrimSuffix(filepath.Base(file), filepath.Ext(file))
	case resp.StatusCode != http.StatusOK:
		err = fmt.Errorf("the site answered: %s", resp.Status)
	default:
		err = errNotFile
	}
	if err != nil {
		return "", "", err
	}
	if err := checkAudio(ctx, file); err != nil {
		return "", "", err
	}
	return file, CleanName(name) + strings.ToLower(filepath.Ext(file)), nil
}

// describe tells whether the answer is a file rather than a page, with its
// name, and its extension when it can be a backing track.
func describe(resp *http.Response) (name, ext string, isFile bool) {
	name = path.Base(resp.Request.URL.Path)
	_, params, err := mime.ParseMediaType(resp.Header.Get("Content-Disposition"))
	if err == nil && params["filename"] != "" {
		name = params["filename"]
	}
	nameExt := strings.ToLower(path.Ext(name))
	name = strings.TrimSuffix(name, path.Ext(name))
	kind, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if ext, ok := audioTypes[kind]; ok {
		return name, ext, true
	}
	switch kind {
	case "", "application/octet-stream", "binary/octet-stream", "application/force-download":
		if nameExt == ".mp3" || nameExt == ".flac" || nameExt == ".wav" {
			return name, nameExt, true
		}
	}
	return name, "", strings.HasPrefix(kind, "audio/") || strings.HasPrefix(kind, "video/")
}

func (d *Downloader) save(resp *http.Response, dest string, progress func(int)) (string, error) {
	if resp.ContentLength > d.maxBytes {
		return "", errTooBig
	}
	f, err := os.Create(dest)
	if err != nil {
		return "", err
	}
	defer f.Close()
	counter := &counter{total: resp.ContentLength, progress: progress}
	n, err := io.Copy(f, io.TeeReader(io.LimitReader(resp.Body, d.maxBytes+1), counter))
	if err != nil {
		return "", fmt.Errorf("the download stopped: %w", err)
	}
	if n > d.maxBytes {
		return "", errTooBig
	}
	return dest, f.Close()
}

// Save writes a file the user has chosen into dir, an empty folder, with the
// same checks as a downloaded one. It returns the file and the name to give it.
func Save(ctx context.Context, r io.Reader, name, dir string) (file, clean string, err error) {
	ext := strings.ToLower(filepath.Ext(name))
	if ext != ".mp3" && ext != ".flac" && ext != ".wav" {
		return "", "", errType
	}
	file = filepath.Join(dir, "track"+ext)
	f, err := os.Create(file)
	if err != nil {
		return "", "", err
	}
	defer f.Close()
	n, err := io.Copy(f, io.LimitReader(r, maxBytes+1))
	if err != nil {
		return "", "", fmt.Errorf("the copy of the file stopped: %w", err)
	}
	if n > maxBytes {
		return "", "", errTooBig
	}
	if err := f.Close(); err != nil {
		return "", "", err
	}
	if err := checkAudio(ctx, file); err != nil {
		return "", "", errSound
	}
	return file, CleanName(strings.TrimSuffix(filepath.Base(name), filepath.Ext(name))) + ext, nil
}

type counter struct {
	done, total int64
	progress    func(int)
}

func (c *counter) Write(p []byte) (int, error) {
	c.done += int64(len(p))
	if c.total > 0 {
		c.progress(int(c.done * 100 / c.total))
	}
	return len(p), nil
}

var percentRe = regexp.MustCompile(`^JC\s+(\d+)`)

// page downloads the audio of a page with yt-dlp, as FLAC.
func (d *Downloader) page(ctx context.Context, link, dir string, progress func(int)) (string, error) {
	tool, err := d.lookPath(pageTool)
	if err != nil {
		return "", errNotFile
	}
	cmd := exec.CommandContext(ctx, tool,
		"--ignore-config", "--no-playlist", "--playlist-items", "1",
		// Known sites only: any other page could lead to the local network.
		"--use-extractors", "default,-generic",
		"--match-filters", "!is_live", "--max-filesize", strconv.FormatInt(d.maxBytes, 10),
		"--socket-timeout", "20", "--no-part", "--no-mtime",
		"--format", "bestaudio/best", "--extract-audio", "--audio-format", "flac",
		"--newline", "--progress", "--progress-template", "download:JC %(progress._percent_str)s",
		"--output", fmt.Sprintf("%%(title).%dB.%%(ext)s", maxNameLen),
		"--", link)
	cmd.Dir = dir
	// It runs FFmpeg: a cancel stops both.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 5 * time.Second
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return "", err
	}
	if err := cmd.Start(); err != nil {
		return "", fmt.Errorf("cannot start yt-dlp: %w", err)
	}
	lines := bufio.NewScanner(stdout)
	for lines.Scan() {
		if m := percentRe.FindStringSubmatch(lines.Text()); m != nil {
			percent, _ := strconv.Atoi(m[1])
			progress(percent)
		}
	}
	io.Copy(io.Discard, stdout) // a line too long for the scanner
	if err := cmd.Wait(); err != nil {
		return "", fmt.Errorf("yt-dlp: %s", lastError(stderr.String(), err))
	}
	found, _ := filepath.Glob(filepath.Join(globEscape(dir), "*.flac"))
	if len(found) != 1 {
		return "", errors.New("yt-dlp found no audio to download there (live, too big or empty)")
	}
	return found[0], nil
}

func globEscape(dir string) string {
	return regexp.MustCompile(`[\\*?\[]`).ReplaceAllString(dir, `\$0`)
}

// lastError is the last error yt-dlp gave, short enough for the page.
func lastError(stderr string, err error) string {
	text := err.Error()
	for _, line := range strings.Split(stderr, "\n") {
		if rest, ok := strings.CutPrefix(line, "ERROR: "); ok {
			text = rest
		}
	}
	if strings.Contains(text, "Unsupported URL") || strings.Contains(text, "No suitable extractor") {
		return "this site is not supported"
	}
	text, _, _ = strings.Cut(text, "; please report")
	return truncate(text, 300)
}

// checkAudio refuses a file that is not of the format its name says.
func checkAudio(ctx context.Context, file string) error {
	probe, err := exec.LookPath("ffprobe")
	if err != nil {
		return nil // comes with FFmpeg, needed anyway to record
	}
	// The format is imposed: a playlist in disguise must not be followed.
	out, err := exec.CommandContext(ctx, probe, "-v", "error", "-f", filepath.Ext(file)[1:],
		"-show_entries", "stream=sample_rate,channels:format=duration", "-of", "default=nw=1:nk=0", "file:"+file).Output()
	rate := regexp.MustCompile(`(?m)^sample_rate=[1-9]`)
	if err != nil || !rate.Match(out) {
		return errors.New("this link does not give a readable audio file")
	}
	return nil
}

// CleanName makes a file name, without extension, of any title.
func CleanName(title string) string {
	name := strings.Map(func(r rune) rune {
		if r == utf8.RuneError || unicode.IsControl(r) || strings.ContainsRune(`/\:*?"<>|%`, r) {
			return ' '
		}
		return r
	}, title)
	for strings.Contains(name, "..") {
		name = strings.ReplaceAll(name, "..", ".")
	}
	name = strings.Join(strings.Fields(name), " ")
	name = strings.Trim(truncate(strings.TrimLeft(name, " .-"), maxNameLen), " .")
	if name == "" {
		return "Track"
	}
	return name
}

// truncate cuts a text to n bytes at most, between two characters.
func truncate(text string, n int) string {
	if len(text) <= n {
		return text
	}
	for n > 0 && !utf8.RuneStart(text[n]) {
		n--
	}
	return text[:n]
}
