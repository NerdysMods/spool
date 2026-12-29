package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// When two copies of an episode want the same name, Spool compares the videos. The
// better one keeps the name and the other goes to a "Spool duplicates" folder outside
// the show folders. Nothing is deleted.

const asideName = "Spool duplicates"

type Quality struct {
	Path   string  `json:"path"`
	Size   int64   `json:"size"`
	Secs   float64 `json:"secs"`
	Width  int     `json:"width"`
	Height int     `json:"height"`
	Codec  string  `json:"codec"`
	Rate   float64 `json:"rate"` // video and sound together, in bits a second
	Sound  int     `json:"sound"`
	Lines  bool    `json:"lines"`         // interlaced, the "i" in 1080i
	Bad    string  `json:"bad,omitempty"` // why it couldn't be read
	Say    string  `json:"say"`
}

type Verdict struct {
	A      Quality `json:"a"`
	B      Quality `json:"b"`
	Better string  `json:"better"` // the path to keep, empty if it isn't clear
	Why    string  `json:"why"`
	Sure   bool    `json:"sure"` // clear enough to go ahead without being asked
}

var (
	seenMu sync.Mutex
	seen   = map[string]Quality{}
	codecs = map[string]string{"hevc": "HEVC", "h264": "H.264", "av1": "AV1", "vp9": "VP9", "mpeg2video": "MPEG-2", "mpeg1video": "MPEG-1", "mpeg4": "MPEG-4", "msmpeg4v3": "MPEG-4", "vc1": "VC-1", "wmv3": "WMV"}
	// how much picture each format gets out of the same number of bits, next to H.264
	thrift = map[string]float64{"hevc": 1.6, "av1": 1.9, "vp9": 1.5, "mpeg4": 0.65, "msmpeg4v3": 0.6, "mpeg2video": 0.5, "mpeg1video": 0.35, "wmv3": 0.75}
)

func look(ctx context.Context, p string) Quality {
	q := Quality{Path: p}
	fi, err := os.Stat(p)
	if err != nil {
		q.Bad = "it can't be opened"
		q.Say = "Can't be opened"
		return q
	}
	q.Size = fi.Size()
	key := fmt.Sprint(p, fi.Size(), fi.ModTime().UnixNano())
	seenMu.Lock()
	old, ok := seen[key]
	seenMu.Unlock()
	if ok {
		return old
	}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	raw, err := quiet(exec.CommandContext(ctx, tool("ffprobe"), "-v", "error", "-show_entries", "format=duration:stream=codec_type,codec_name,width,height,channels,field_order", "-of", "json", "-i", p)).Output()
	var d struct {
		Format  struct{ Duration string }
		Streams []struct {
			Type     string `json:"codec_type"`
			Codec    string `json:"codec_name"`
			Width    int
			Height   int
			Channels int
			Order    string `json:"field_order"`
		}
	}
	if err == nil {
		err = json.Unmarshal(raw, &d)
	}
	for _, s := range d.Streams {
		if s.Type == "video" && s.Codec != "mjpeg" && s.Codec != "png" && q.Width == 0 {
			q.Width, q.Height, q.Codec = s.Width, s.Height, s.Codec
			q.Lines = s.Order != "" && s.Order != "progressive" && s.Order != "unknown"
		}
		if s.Type == "audio" {
			q.Sound = max(q.Sound, s.Channels)
		}
	}
	q.Secs, _ = strconv.ParseFloat(d.Format.Duration, 64)
	if q.Secs > 0 {
		q.Rate = float64(q.Size) * 8 / q.Secs
	}
	if ctx.Err() != nil {
		q.Bad = "reading it took too long"
	} else if err != nil || q.Width == 0 || q.Secs < 1 {
		q.Bad = "it looks broken or unfinished"
	}
	q.Say = q.say()
	if ctx.Err() == nil {
		seenMu.Lock()
		seen[key] = q
		seenMu.Unlock()
	}
	return q
}

func (q Quality) say() string {
	size := fmt.Sprintf("%.0f MB", float64(q.Size)/1e6)
	if q.Size >= 1e9 {
		size = fmt.Sprintf("%.2f GB", float64(q.Size)/1e9)
	}
	if q.Bad != "" {
		return "Can't be read: " + q.Bad + ", " + size
	}
	c := codecs[q.Codec]
	if c == "" {
		c = q.Codec
	}
	n := int(q.Secs + 0.5)
	long := fmt.Sprintf("%d:%02d", n/60, n%60)
	if n >= 3600 {
		long = fmt.Sprintf("%d:%02d:%02d", n/3600, n/60%60, n%60)
	}
	return fmt.Sprintf("%dx%d%s, %s, %s long, %s", q.Width, q.Height, map[bool]string{true: " interlaced"}[q.Lines], c, long, size)
}

// picture estimates how good it looks: bits a second, allowing for the format.
func (q Quality) picture() float64 {
	t := thrift[q.Codec]
	if t == 0 {
		t = 1
	}
	return q.Rate * t
}

var (
	reFlawed  = regexp.MustCompile(`(?i)partial|corrupt|missing (?:ending|beginning|start|outro|end|a few|two|very)|segments? \d|part of|clipped|hard ?subs?\b`)
	reHybrid  = regexp.MustCompile(`(?i)\bhybrid\b`)
	reStation = regexp.MustCompile(`\b(?:K[A-Z]{3}|W[A-Z]{3})\b|WGN|CW\d|Fox\d+|Q13|ZoneReality|CourtTV|C&I|Reelz|Pluto|Roku|\bFX\b|Mediacorp|ShowcaseActionTV|Spike|CTV2|PMNT|Cloo`)
	reAdFree  = regexp.MustCompile(`\bWOC\b`)
	origins   = []struct {
		is   *regexp.Regexp
		rank int
		name string
	}{
		{regexp.MustCompile(`(?i)remux`), 5, "a straight disc copy"},
		{regexp.MustCompile(`(?i)web-?dl`), 4, "an original web copy"},
		{regexp.MustCompile(`(?i)hdtv`), 3, "an HDTV recording"},
		{regexp.MustCompile(`(?i)web-?rip|\bweb\b`), 2, "a re-encoded web copy"},
		{regexp.MustCompile(`(?i)vhs`), 1, "a VHS copy"},
	}
)

// label is what a file's own name, and that of a folder made for it, say about it.
func label(p string) string {
	s := filepath.Base(p)
	if d := filepath.Base(filepath.Dir(p)); d != "" {
		if _, ok := episodeDir(d); ok {
			s = d + " " + s
		}
	}
	return s
}

func origin(s string) (int, string) {
	for _, o := range origins {
		if o.is.MatchString(s) {
			return o.rank, o.name
		}
	}
	return 0, ""
}

// judge picks between two copies. a is the one already in place, which wins a tie.
// The picture decides before anything else does, and file size only counts at the end.
func judge(a, b Quality, sameNumber bool) Verdict {
	v := Verdict{A: a, B: b}
	slow := func(q Quality) bool { return strings.Contains(q.Bad, "too long") || strings.Contains(q.Bad, "opened") }
	pick := func(q Quality, sure bool, why string) Verdict {
		v.Better, v.Why, v.Sure = q.Path, why, sure && sameNumber
		if sure && !sameNumber {
			v.Why += ", but their names had different numbers, so check they're the same episode"
		}
		return v
	}
	switch {
	case slow(a) || slow(b) || a.Bad != "" && b.Bad != "":
		v.Why = "Couldn't read them well enough to compare"
		return v
	case a.Bad != "":
		return pick(b, false, "The other one "+strings.TrimPrefix(a.Bad, "it "))
	case b.Bad != "":
		return pick(a, false, "The other one "+strings.TrimPrefix(b.Bad, "it "))
	}
	// A word only counts if just one of the names has it, since both share the title.
	la, lb := label(a.Path), label(b.Path)
	only := func(re *regexp.Regexp) int {
		x, y := re.MatchString(la), re.MatchString(lb)
		return map[bool]int{true: 1}[x] - map[bool]int{true: 1}[y]
	}
	switch only(reHybrid) {
	case 1:
		return pick(a, true, "It's a Hybrid version")
	case -1:
		return pick(b, true, "It's a Hybrid version")
	}
	switch only(reFlawed) {
	case 1:
		return pick(b, true, "The other one's name says it's partial or damaged")
	case -1:
		return pick(a, true, "The other one's name says it's partial or damaged")
	}
	if gap := math.Abs(a.Secs - b.Secs); gap > max(60, 0.05*max(a.Secs, b.Secs)) {
		v.Why = "They're different lengths, so one may have ads, be cut short or be another episode"
		return v
	}
	pa, pb := float64(a.Width*a.Height), float64(b.Width*b.Height)
	hi, lo := a, b
	if pb > pa {
		hi, lo = b, a
	}
	if r := max(pa, pb) / min(pa, pb); r > 1.25 {
		if hi.picture()/max(pa, pb) < 0.5 { // about 1 Mbps at 1080p
			v.Why = "One has a bigger picture, but it's squeezed so small that it may look worse"
			return v
		}
		return pick(hi, true, fmt.Sprintf("Sharper picture, %dp against %dp", hi.Height, lo.Height))
	}
	if a.Lines != b.Lines {
		q := a
		if a.Lines {
			q = b
		}
		return pick(q, true, fmt.Sprintf("%dp is smoother than %di", q.Height, q.Height))
	}
	station := func(s string) bool { return reStation.MatchString(s) && !reAdFree.MatchString(s) }
	if x, y := station(la), station(lb); x != y {
		q := a
		if x {
			q = b
		}
		return pick(q, true, "The other one was recorded off a TV station, so it's more likely to have ads")
	}
	ra, na := origin(la)
	rb, nb := origin(lb)
	if ra > 0 && rb > 0 && ra != rb {
		if ra > rb {
			return pick(a, true, "The picture size is the same, but it's "+na+" and the other is "+nb)
		}
		return pick(b, true, "The picture size is the same, but it's "+nb+" and the other is "+na)
	}
	qa, qb := a.picture(), b.picture()
	switch {
	case qa > 1.15*qb:
		return pick(a, true, "Same size picture, but more detail in it")
	case qb > 1.15*qa:
		return pick(b, true, "Same size picture, but more detail in it")
	case a.Sound > b.Sound:
		return pick(a, true, "The picture is about the same, and it has better sound")
	case b.Sound > a.Sound:
		return pick(b, true, "The picture is about the same, and it has better sound")
	case a.Size == b.Size:
		return pick(a, true, "They look identical, so the one already in place stays")
	}
	return pick(a, true, "They're about the same, so the one already in place stays")
}

func compare(ctx context.Context, a, b string) (Verdict, error) {
	if !exists(tool("ffprobe")) {
		return Verdict{}, errors.New("Set up the YouTube tools first. Spool uses one of them to compare videos.")
	}
	for _, p := range []string{a, b} {
		if !filepath.IsAbs(p) || !isVideo(p) {
			return Verdict{}, errors.New("That isn't a video")
		}
	}
	var qa, qb Quality
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); qa = look(ctx, a) }()
	go func() { defer wg.Done(); qb = look(ctx, b) }()
	wg.Wait()
	x, y := parse(filepath.Base(a), parents(filepath.Dir(a))), parse(filepath.Base(b), parents(filepath.Dir(b)))
	return judge(qa, qb, x.Season == y.Season && slices.Equal(x.Eps, y.Eps) && x.Part == y.Part), nil
}

// asideRoot is the folder for copies that aren't kept: the one in Settings, or a
// suggestion next to the folder that holds the shows, so Plex doesn't list it with them.
func asideRoot(p string) (root, show string) {
	dir := home(filepath.Dir(p))
	if _, ok := seasonMark(filepath.Base(dir)); ok {
		dir = filepath.Dir(dir)
	}
	show = filepath.Base(dir)
	if root = settings().Dupes; root == "" {
		root = filepath.Join(filepath.Dir(filepath.Dir(dir)), asideName)
	}
	return
}

func aside(p string) string {
	root, show := asideRoot(p)
	base := filepath.Base(p)
	ext := filepath.Ext(base)
	to := filepath.Join(root, show, base)
	for n := 2; exists(to) && n < 100; n++ {
		to = filepath.Join(root, show, fmt.Sprintf("%s (%d)%s", strings.TrimSuffix(base, ext), n, ext))
	}
	return to
}

type DupesPlace struct {
	Path string `json:"path"`
	Set  bool   `json:"set"`
	Here bool   `json:"here"` // the folder exists
}

// dupesPlace tells whether there's a folder to use, or suggests one.
func dupesPlace(from string) DupesPlace {
	root := settings().Dupes
	d := DupesPlace{Path: root, Set: root != ""}
	if !d.Set && from != "" {
		d.Path, _ = asideRoot(from)
	}
	fi, err := os.Stat(d.Path)
	d.Here = d.Path != "" && err == nil && fi.IsDir()
	return d
}

// setDupes saves the folder, and makes it if it isn't there.
func setDupes(p string) error {
	p = strings.Trim(strings.TrimSpace(p), `"`)
	if p != "" {
		p = filepath.Clean(p)
		if !filepath.IsAbs(p) {
			return errors.New("That needs to be a full path, such as \\\\server\\Media\\Duplicates")
		}
		if err := os.MkdirAll(p, 0o755); err != nil {
			return errors.New("Couldn't make that folder: " + plain(err))
		}
	}
	return editSettings(func(s *Settings) { s.Dupes = p })
}

// pairUp finds videos that want the same name, and applies the choice of which to keep.
func pairUp(q PlanRequest, out []Planned) {
	at := map[string][]int{}
	for i, r := range q.Rows {
		if p := out[i]; isVideo(r.Name) && p.To != "" && (p.Status == "ready" || p.Status == "same") {
			at[strings.ToLower(p.To)] = append(at[strings.ToLower(p.To)], i)
		}
	}
	row := map[string]int{}
	for i, r := range q.Rows {
		row[strings.ToLower(r.Path)] = i
	}
	used := map[string]bool{}
	for target, is := range at {
		i, j := is[0], -1
		var other string
		switch {
		case len(is) == 2:
			j = is[1]
			if strings.EqualFold(q.Rows[j].Path, out[j].To) { // i is the one already in place
				i, j = j, i
			}
			other = q.Rows[j].Path
		case len(is) == 1 && !strings.EqualFold(q.Rows[i].Path, out[i].To) && exists(out[i].To):
			if _, listed := row[target]; listed {
				continue // that file is on the list, and is getting another name
			}
			other = out[i].To
		default:
			continue
		}
		a, b := q.Rows[i].Path, other
		out[i].Rival, out[i].Pair = b, target
		if j >= 0 {
			out[j].Rival, out[j].Pair = a, target
		}
		keep := q.Keep[target]
		if keep != a && keep != b {
			continue
		}
		lose := a
		if keep == a {
			lose = b
		}
		to := aside(lose)
		for n := 2; used[strings.ToLower(to)]; n++ {
			e := filepath.Ext(to)
			to = fmt.Sprintf("%s (%d)%s", strings.TrimSuffix(to, e), n, e)
		}
		used[strings.ToLower(to)] = true
		for _, k := range []int{i, j} {
			if k < 0 {
				continue
			}
			p := &out[k]
			if q.Rows[k].Path == lose {
				p.To, p.Rel, p.Status, p.Note, p.Guess, p.Aside = to, filepath.Join(filepath.Base(filepath.Dir(filepath.Dir(to))), filepath.Base(filepath.Dir(to)), filepath.Base(to)), "ready", "", false, true
				continue
			}
			if p.Status != "same" {
				p.Status = "ready"
			}
			p.freed = true
			if j < 0 { // the copy it replaces isn't on the list, so its move goes with this one
				p.First = []Move{{From: lose, To: to, Aside: true}}
			}
		}
	}
}

// asideFirst puts the moves that make room ahead of the ones that need it.
func asideFirst(ms []Move) int {
	slices.SortStableFunc(ms, func(a, b Move) int {
		x, y := a.Aside, b.Aside
		switch {
		case x && !y:
			return -1
		case y && !x:
			return 1
		}
		return 0
	})
	n := 0
	for n < len(ms) && ms[n].Aside {
		n++
	}
	return n
}
