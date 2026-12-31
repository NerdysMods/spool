package main

import (
	"path"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

// Item is one file, plus whatever its name tells us.
type Item struct {
	Path   string `json:"path"`
	Dir    string `json:"dir"`
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	Kind   string `json:"kind"` // show, movie, music, extra or unknown
	Show   string `json:"show"` // show or movie name as read from the file
	Year   int    `json:"year"`
	Season int    `json:"season"` // -1 when unknown
	Eps    []int  `json:"eps"`
	Part   string `json:"part"` // the "b" in "Episode 08b"
	Abs    int    `json:"abs"`
	Loose  bool   `json:"loose,omitempty"` // a bare number, with the season only from its folder
	Date   string `json:"date"`
	Ext    string `json:"ext"` // includes subtitle language, e.g. ".en.srt"
	Group  string `json:"group"`
	Title  string `json:"title"`          // episode title already in the name
	Root   string `json:"root"`           // the folder it was added from
	Home   string `json:"home,omitempty"` // for an extra, the folder of its show or movie
	Of     string `json:"of,omitempty"`   // for a caption, the movie it goes with
	Track  *Track `json:"track,omitempty"`
	Known  *Known `json:"known,omitempty"`
	New    bool   `json:"new,omitempty"` // for the library check, a file that wasn't there before
	Old    bool   `json:"old,omitempty"` // and one that only came along with its show
	mod    int64
	part   bool // a download program is still writing it
}

var videoExt = set("mkv mp4 avi m4v mov wmv ts m2ts mpg mpeg webm flv ogm divx vob")
var subExt = set("srt ass ssa sub idx vtt smi")
var langs = set("en eng es spa fr fre fra de ger deu it ita pt por pt-br nl dut nld sv swe no nor da dan fi fin pl pol ru rus ja jpn ko kor zh chi zho ar ara he heb hi hin tr tur cs cze ces el gre ell hu hun ro rum ron uk ukr vi vie th tha id ind forced sdh cc default")

// moreLangs are less common. Some are words too ("cat", "may", "lit"), so they count as a
// language only where the rest of the name shows it isn't written with dots for spaces.
var moreLangs = set("bg bul hr hrv sr srp sk slk slo sl slv lt lit lv lav et est is isl ice sq sqi alb mk mkd mac bs bos ca cat eu eus baq gl glg cy cym wel ga gle af afr sw swa ms msa may tl tgl fil fa fas per ur urd bn ben ta tam te tel ml mal kn kan mr mar gu guj pa pan ne nep si sin km khm lo lao my mya bur mn mon ka kat geo hy hye arm az aze kk kaz uz uzb be bel la lat nb nob nn nno pob es-419 es-mx es-es pt-pt fr-ca en-gb en-us zh-cn zh-tw zh-hans zh-hant")

var reCode = regexp.MustCompile(`[\s)\]]|\d[^.]*$`)

func isLang(rest, w string) bool {
	w = strings.ToLower(w)
	return langs[w] || moreLangs[w] && (strings.Contains(w, "-") || reCode.MatchString(rest))
}

func set(s string) map[string]bool {
	m := map[string]bool{}
	for _, f := range strings.Fields(s) {
		m[f] = true
	}
	return m
}

var (
	reSite    = regexp.MustCompile(`(?i)^\s*[\[(]?\s*www[\s._]+[a-z0-9-]+[\s._]+[a-z]{2,6}\s*[\])]?[\s._]*-*[\s._]*`)
	reGroup   = regexp.MustCompile(`^\s*\[[^\]]{1,40}\][\s._-]*`)
	reSE      = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])s(\d{1,4})[\s._-]*e(?:p)?[\s._]*(\d{1,4})`)
	reTailE   = regexp.MustCompile(`(?i)^([\s._]*-?[\s._]*)e(\d{1,4})`)
	reFull    = regexp.MustCompile(`(?i)^[\s._]*(?:&|and|\+|,|-)[\s._]*(?:s\d{1,4}[\s._]?e|\d{1,2}x)(\d{1,4})`)
	reAndN    = regexp.MustCompile(`(?i)^[\s._]*(?:&|\+|,|-|and|to)[\s._]*(?:episode|ep|e)?[\s._]*(\d{1,4})(?:[^\d]|$)`)
	reTailN   = regexp.MustCompile(`^-(\d{2,3})(?:[\s._\])-]|$)`)
	reX       = regexp.MustCompile(`(?i)(?:^|[\s._\[(-])(\d{1,2})x(\d{2,3})(?:[^\d]|$)`)
	reWords   = regexp.MustCompile(`(?i)season[\s._-]*(\d{1,3})[\s._,-]*(?:episode|ep)[\s._-]*(\d{1,4})`)
	reDate    = regexp.MustCompile(`(?:^|[\s._\[(-])((?:19|20)\d\d)[\s._-](0[1-9]|1[0-2])[\s._-](0[1-9]|[12]\d|3[01])(?:[^\d]|$)`)
	reAnime   = regexp.MustCompile(`^(.+?)\s-\s(\d{1,4})(?:v\d)?(?:\s|\[|\(|$)`)
	reLoneEp  = regexp.MustCompile(`(?i)^(?:episode|ep|e)?[\s._-]*(\d{1,3})(?:[\s._-]|$)`)
	reSeasonD = regexp.MustCompile(`(?i)(?:^|[\s._-])(?:season|series|s)[\s._-]*(\d{1,4})(?:[\s._-]|$)`)
	reOnlySea = regexp.MustCompile(`(?i)^(?:(?:season|series|s)[\s._-]*\d{1,4}|specials?|extras?|subs?|subtitles?|featurettes)$`)
	reSpecial = regexp.MustCompile(`(?i)^specials?(?:\s*[(\[][^)\]]*[)\]])?$`)
	reYearEnd = regexp.MustCompile(`^(.+?)[\s(\[]+((?:19|20)\d\d)[\s)\]]*$`)
	reYear    = regexp.MustCompile(`\b(?:19|20)\d\d\b`)
	reJunk    = regexp.MustCompile(`(?i)(?:^|[\s._\[(-])(?:2160p|1440p|1080[pi]|720p|576p|480p|4k|uhd|blu-?ray|b[dr]-?rip|web-?dl|web-?rip|hdtv|dvd-?rip|dvd|remux|x26[45]|h[\s.]?26[45]|hevc|av1|xvid|10bit|hdr10?|proper|repack|complete|web[\s._-]+(?:h[\s.]?26[45]|x26[45])|nf[\s._-]+web|amzn|dsnp|hmax|pcok|atvp|dd[p+]?[257][\s.][01]|aac(?:[257][\s.][01])?|e?ac3|dts)(?:[\s._\])-]|$)`)
	reSample  = regexp.MustCompile(`(?i)(?:^|[\s._-])sample(?:[\s._-]|$)`)
	reHalf    = regexp.MustCompile(`^\.\d(?:[\s_-]|$)`)
	rePart    = regexp.MustCompile(`(?i)^([a-d])(?:[\s._-]|$)`)
	reSpace   = regexp.MustCompile(`\s+`)
)

func splitExt(name string) (base, ext string) {
	e := path.Ext(name)
	base = strings.TrimSuffix(name, e)
	ext = strings.ToLower(e)
	if subExt[strings.TrimPrefix(ext, ".")] {
		for i := 0; i < 3; i++ {
			j := strings.LastIndex(base, ".")
			if j <= 0 || !isLang(base[:j], base[j+1:]) {
				break
			}
			ext = strings.ToLower(base[j:]) + ext
			base = base[:j]
		}
	}
	return
}

func isMedia(name string) bool {
	e := strings.ToLower(strings.TrimPrefix(path.Ext(name), "."))
	return (videoExt[e] || subExt[e]) && !strings.HasPrefix(name, ".")
}

func isAudio(name string) bool {
	low := strings.ToLower(name)
	return audioExt[strings.TrimPrefix(path.Ext(low), ".")] && !strings.HasPrefix(low, ".") && !strings.HasPrefix(low, "theme.")
}

func tidy(s string) string {
	s = strings.NewReplacer("_", " ", ".", " ").Replace(s)
	s = reSpace.ReplaceAllString(s, " ")
	return strings.TrimLeft(strings.TrimRight(s, " -([,+"), " -)],+")
}

// nameYear splits "The Office (2005)" into its name and year.
func nameYear(s string) (string, int) {
	s = tidy(s)
	if m := reYearEnd.FindStringSubmatch(s); m != nil {
		y, _ := strconv.Atoi(m[2])
		return tidy(m[1]), y
	}
	return closed(s), 0
}

// closed drops a trailing bracket that was never opened, and keeps "(Too Hot For TV)" whole.
func closed(s string) string {
	for {
		s = strings.TrimSpace(s)
		if strings.HasSuffix(s, ")") && strings.Count(s, "(") < strings.Count(s, ")") ||
			strings.HasSuffix(s, "]") && strings.Count(s, "[") < strings.Count(s, "]") {
			s = s[:len(s)-1]
			continue
		}
		return s
	}
}

// oldTitle reads the episode title after "S01E01", if there is one.
func oldTitle(rest string) string {
	if m := reJunk.FindStringIndex(rest); m != nil {
		rest = rest[:m[0]]
	}
	rest = tidy(strings.TrimLeft(rest, " ._-)]"))
	if len(norm(rest)) < 3 {
		return ""
	}
	return closed(rest)
}

func stripPrefix(s string) string {
	s = reSite.ReplaceAllString(s, "")
	if t := reGroup.ReplaceAllString(s, ""); t != "" {
		s = t
	}
	return s
}

func atoi(s string) int { n, _ := strconv.Atoi(s); return n }

// parse reads one filename. dirs are its parent folder names, nearest first.
func parse(name string, dirs []string) Item {
	it := Item{Name: name, Season: -1, Eps: []int{}, Kind: "unknown"}
	base, ext := splitExt(name)
	it.Ext = ext
	base = stripPrefix(base)

	show := func(before string) {
		it.Kind = "show"
		it.Show, it.Year = nameYear(before)
		if it.Show == "" {
			it.Show, it.Year = showFromDirs(dirs)
		}
	}
	switch {
	case reSE.MatchString(base):
		m := reSE.FindStringSubmatchIndex(base)
		it.Season = atoi(base[m[2]:m[3]])
		it.Eps, it.Title = tail(atoi(base[m[4]:m[5]]), it.lettered(base[m[1]:]))
		show(base[:m[0]])
		if reHalf.MatchString(base[m[1]:]) { // "S03E11.5" is somebody's own numbering for a second part
			it.Kind, it.Show, it.Eps, it.Title = "unknown", tidy(base), []int{}, ""
		}
	case reWords.MatchString(base):
		m := reWords.FindStringSubmatchIndex(base)
		it.Season = atoi(base[m[2]:m[3]])
		it.Eps, it.Title = spoken(atoi(base[m[4]:m[5]]), it.lettered(base[m[5]:]))
		show(base[:m[0]])
	case reX.MatchString(base):
		m := reX.FindStringSubmatchIndex(base)
		it.Season = atoi(base[m[2]:m[3]])
		it.Eps, it.Title = tail(atoi(base[m[4]:m[5]]), it.lettered(base[m[5]:]))
		show(base[:m[0]])
	case reDate.MatchString(base):
		m := reDate.FindStringSubmatchIndex(base)
		it.Date = base[m[2]:m[3]] + "-" + base[m[4]:m[5]] + "-" + base[m[6]:m[7]]
		it.Title = oldTitle(base[m[7]:])
		show(base[:m[0]])
	default:
		sea := seasonFromDirs(dirs)
		if m := reLoneEp.FindStringSubmatch(base); m != nil && sea >= 0 {
			it.Season, it.Eps, it.Title, it.Loose = sea, []int{atoi(m[1])}, oldTitle(base[len(m[0]):]), true
			show("")
			break
		}
		if m := reAnime.FindStringSubmatch(strings.ReplaceAll(base, "_", " ")); m != nil && !(len(m[2]) == 4 && atoi(m[2]) > 1900) {
			show(m[1])
			it.Title = oldTitle(base[len(m[0]):])
			if sea >= 0 {
				it.Season, it.Eps, it.Loose = sea, []int{atoi(m[2])}, true
			} else {
				it.Abs = atoi(m[2])
			}
			break
		}
		if sea >= 0 { // an extra inside a season folder isn't a movie
			it.Show, it.Season = tidy(base), sea
			break
		}
		movie(&it, base)
	}
	if it.Show == "" {
		it.Kind = "unknown"
	}
	if it.Kind != "unknown" {
		it.Show, it.Title = nice(it.Show), nice(it.Title)
	}
	if it.Kind == "show" {
		it.Group = "show:" + norm(it.Show)
		if it.Year > 0 {
			it.Group += strconv.Itoa(it.Year)
		}
	}
	return it
}

// lettered takes the "b" off what follows "Episode 08" in "Episode 08b Recap".
func (it *Item) lettered(rest string) string {
	if m := rePart.FindStringSubmatch(rest); m != nil {
		it.Part = strings.ToLower(m[1])
		return rest[1:]
	}
	return rest
}

// spoken reads the rest of "Episode 14 & 15 The Reunion", counting only the next number
// up, so "Episode 9 - 24 Hours Later" stays one episode.
func spoken(first int, rest string) ([]int, string) {
	eps := []int{first}
	for {
		m := reAndN.FindStringSubmatchIndex(rest)
		if m == nil || atoi(rest[m[2]:m[3]]) != eps[len(eps)-1]+1 {
			return eps, oldTitle(rest)
		}
		eps = append(eps, eps[len(eps)-1]+1)
		rest = rest[m[3]:]
	}
}

// tail picks up multi-episode files: E01E02, E01-E03, E01-02.
func tail(first int, rest string) ([]int, string) {
	eps := []int{first}
	for {
		last, n, dash := eps[len(eps)-1], 0, false
		if m := reTailE.FindStringSubmatch(rest); m != nil {
			n, dash = atoi(m[2]), strings.Contains(m[1], "-")
			rest = rest[len(m[0]):]
		} else if m := reFull.FindStringSubmatch(rest); m != nil { // "42x06 & 42x07", "S01E06 + S01E07"
			n = atoi(m[1])
			rest = rest[len(m[0]):]
		} else if m := reTailN.FindStringSubmatch(rest); m != nil {
			n, dash = atoi(m[1]), true
			rest = rest[1+len(m[1]):]
		} else {
			return eps, oldTitle(rest)
		}
		if n <= last || n-last > 12 {
			return eps, oldTitle(rest)
		}
		if dash {
			for i := last + 1; i < n; i++ {
				eps = append(eps, i)
			}
		}
		eps = append(eps, n)
	}
}

func movie(it *Item, base string) {
	cut, found := len(base), false
	if m := reJunk.FindStringIndex(base); m != nil && m[0] > 0 {
		cut, found = m[0], true
	}
	// The last year before the quality tags is the release year, so
	// "Blade Runner 2049 2017" and "1917 2019" both come out right.
	ms := reYear.FindAllStringIndex(strings.ReplaceAll(base[:cut], "_", " "), -1)
	if n := len(ms); n > 0 && ms[n-1][0] > 0 {
		it.Year, cut, found = atoi(base[ms[n-1][0]:ms[n-1][1]]), ms[n-1][0], true
	}
	it.Show = closed(tidy(base[:cut]))
	if found && it.Show != "" {
		it.Kind = "movie"
		it.Group = "movie:" + norm(it.Show) + strconv.Itoa(it.Year)
	}
}

func showFromDirs(dirs []string) (string, int) {
	for i, d := range dirs {
		if i > 3 {
			break
		}
		d = stripPrefix(d)
		if reOnlySea.MatchString(strings.TrimSpace(d)) {
			continue
		}
		cut := len(d)
		for _, re := range []*regexp.Regexp{reSE, reSeasonD, reJunk} {
			if m := re.FindStringIndex(d); m != nil {
				cut = min(cut, m[0])
			}
		}
		if n, y := nameYear(d[:cut]); n != "" {
			return n, y
		}
	}
	return "", 0
}

func seasonFromDirs(dirs []string) int {
	for i, d := range dirs {
		if i > 1 {
			break
		}
		if reSpecial.MatchString(strings.TrimSpace(d)) {
			return 0
		}
		if m := reSeasonD.FindStringSubmatch(d); m != nil {
			return atoi(m[1])
		}
	}
	return -1
}

// norm makes names comparable: "Law & Order" == "law.and.order".
func norm(s string) string {
	s = strings.ReplaceAll(strings.ToLower(s), "&", "and")
	var b strings.Builder
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}
