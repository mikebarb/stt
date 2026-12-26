package tags

import (
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Family is a section of the catalogue: the genres sharing a two-character
// code prefix (01 L'Abri, 02 Apologetics, ... 11 Christianity and the arts).
type Family struct {
	Code   string
	Name   string
	About  string
	Genres []Genre
}

var familyInfo = map[string]struct{ Name, About string }{
	"01": {"L'Abri", "introductions to the work of L'Abri, and recorded discussions or question-and-answer sessions."},
	"02": {"Apologetics", "the role of apologetics, the case for Christianity, and science and faith."},
	"03": {"A critique of secular thought", "history, philosophy, science, psychology, politics and economics, contemporary culture, sexuality and gender."},
	"04": {"A critique of religious thought", "evangelicalism, Catholicism, liberalism, sects and cults, Islam and Judaism, eastern religions, Eastern Orthodoxy."},
	"05": {"The Bible", "inspiration and authority, canonicity, interpretation."},
	"06": {"Exposition of the Bible", "exposition of a book or passage of the Old or New Testament."},
	"07": {"Biblical doctrine", "general doctrine, creation and the fall, Christ, salvation, the Holy Spirit, the church and sacraments, prophecy."},
	"08": {"The Christian life", "spirituality, ethics, prayer, suffering, work, personal issues, guidance, mission, sport, hospitality."},
	"09": {"Christian relationships", "sexuality, marriage, male and female, family, singleness, friendship, identity, community."},
	"10": {"The Christian in society", "psychology, medical ethics, economics, poverty, politics, war, nature, education, technology, church history, food, race."},
	"11": {"Christianity and the arts", "general arts, painting, classical and popular music, literature and theatre, cinema and film, architecture, music history."},
}

// Families groups genres by their two-character code prefix, in code order.
func Families(genres []Genre) []Family {
	byCode := map[string]*Family{}
	var keys []string
	for _, g := range genres {
		if len(g.Code) < 2 {
			continue
		}
		k := g.Code[:2]
		f, ok := byCode[k]
		if !ok {
			info := familyInfo[k]
			name := info.Name
			if name == "" {
				name = "Section " + k
			}
			f = &Family{Code: k, Name: name, About: info.About}
			byCode[k] = f
			keys = append(keys, k)
		}
		f.Genres = append(f.Genres, g)
	}
	sort.Strings(keys)
	out := make([]Family, 0, len(keys))
	for _, k := range keys {
		out = append(out, *byCode[k])
	}
	return out
}

func FamilyIndex(fams []Family) map[string]Family {
	m := make(map[string]Family, len(fams))
	for _, f := range fams {
		m[f.Code] = f
	}
	return m
}

// familyUserPrompt is the stage-one prompt body. No candidate terms: the
// section is a judgement about the subject, not about word frequency.
func familyUserPrompt(title, speaker, abstract string) string {
	var b strings.Builder
	b.WriteString("Title: ")
	b.WriteString(title)
	b.WriteString("\n")
	if speaker != "" {
		b.WriteString("Speaker: ")
		b.WriteString(speaker)
		b.WriteString("\n")
	}
	b.WriteString("\nAbstract:\n")
	b.WriteString(abstract)
	b.WriteString("\n")
	return b.String()
}

var booksByLength = func() []string {
	bs := append([]string(nil), scriptureBookList...)
	sort.Slice(bs, func(i, j int) bool {
		if len(bs[i]) != len(bs[j]) {
			return len(bs[i]) > len(bs[j])
		}
		return bs[i] < bs[j]
	})
	return bs
}()

var ntBooks = func() map[string]bool {
	m := map[string]bool{}
	for _, b := range scriptureBookList {
		nt := false
		for _, n := range []string{
			"Matthew", "Mark", "Luke", "John", "Acts", "Romans", "1 Corinthians", "2 Corinthians",
			"Galatians", "Ephesians", "Philippians", "Colossians", "1 Thessalonians", "2 Thessalonians",
			"1 Timothy", "2 Timothy", "Titus", "Philemon", "Hebrews", "James", "1 Peter", "2 Peter",
			"1 John", "2 John", "3 John", "Jude", "Revelation",
		} {
			if b == n {
				nt = true
				break
			}
		}
		if nt {
			m[b] = true
		}
	}
	return m
}()

// artCodeWords maps an art-form word in the title to the arts subcode.
var artCodeWords = map[string]string{
	"novel": "11e", "novels": "11e", "literature": "11e", "poetry": "11e",
	"poem": "11e", "theatre": "11e", "theater": "11e", "drama": "11e",
	"film": "11f", "cinema": "11f", "movie": "11f",
	"painting": "11b", "architecture": "11g",
	"art": "11a", "arts": "11a",
}

// TitleCodeHint decides the genre code from the title alone where the title
// states the form: a leading Bible book name gives the exposition code for the
// right testament, an art-form word gives its arts code. Returns "" when the
// title is not decisive.
func TitleCodeHint(title string) (family, code string) {
	lt := strings.ToLower(strings.TrimSpace(title))
	for _, b := range booksByLength {
		lb := strings.ToLower(b)
		if !strings.HasPrefix(lt, lb) {
			continue
		}
		rest := lt[len(lb):]
		decisive := rest == ""
		if !decisive {
			r, _ := utf8.DecodeRuneInString(rest)
			decisive = !unicode.IsLetter(r) && !unicode.IsDigit(r)
		}
		if decisive {
			if ntBooks[b] {
				return "06", "06b"
			}
			return "06", "06a"
		}
	}
	// "…Old Testament / New Testament…" in the title means exposition.
	otnt := map[string]string{"old testament": "06a", "new testament": "06b"}
	for phrase, code := range otnt {
		if strings.Contains(lt, phrase) {
			return "06", code
		}
	}

	for _, tk := range tokenize(title) {
		lw := strings.TrimSuffix(strings.TrimSuffix(tk.Lower, "'s"), "’s")
		if code, ok := artCodeWords[lw]; ok {
			return "11", code
		}
	}
	return "", ""
}
