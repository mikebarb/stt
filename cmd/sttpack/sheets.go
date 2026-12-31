package main

import (
	"encoding/csv"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"
	"unicode/utf8"

	"github.com/mikebarb/stt/internal/pack"
)

// sheetRow is one worklist row as a field map keyed by column name.
type sheetRow map[string]string

// Column order is fixed so a rebuilt sheet keeps the layout the PowerShell
// builders produced and review --csv continues to read it.
var triageColumns = []string{
	"row", "pack", "span", "start_s", "end_s", "dur_s", "start", "end",
	"wpm", "density", "trigger", "model", "context", "flagged",
	"pack_density", "loop_count", "rep_seconds", "mean_conf", "low_conf",
	"decision", "note", "status", "audio", "status_utc", "now_spans",
	"now_density", "vlc", "vim_search",
}

var correctionsColumns = []string{
	"row", "pack", "segment", "start_s", "start", "manual", "from", "to",
	"rule", "context", "audio", "status", "note", "vlc",
}

// ---------------------------------------------------------------------------
// formatting helpers (PowerShell-compatible output)
// ---------------------------------------------------------------------------

func psBool(b bool) string {
	if b {
		return "True"
	}
	return "False"
}

// minSecLabel renders seconds as "24m 44s" for the display columns.
func minSecLabel(seconds float64) string {
	t := int(math.Floor(seconds))
	if t < 0 {
		t = 0
	}
	return fmt.Sprintf("%dm %02ds", t/60, t%60)
}

func round1(v float64) string {
	return strconv.FormatFloat(math.Round(v*10)/10, 'f', -1, 64)
}

func fnum(v float64) string {
	return strconv.FormatFloat(v, 'f', -1, 64)
}

func vlcExePath() string {
	for _, c := range []string{
		`C:\Program Files\VideoLAN\VLC\vlc.exe`,
		`C:\Program Files (x86)\VideoLAN\VLC\vlc.exe`,
	} {
		if _, err := os.Stat(c); err == nil {
			return c
		}
	}
	return "vlc"
}

// ---------------------------------------------------------------------------
// CSV I/O
// ---------------------------------------------------------------------------

// readSheet loads a sheet written either by this tool or by the retired
// PowerShell builders (UTF-8 with BOM). A missing file is an empty sheet.
func readSheet(path string) ([]sheetRow, error) {
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	defer f.Close()

	r := csv.NewReader(f)
	r.FieldsPerRecord = -1
	recs, err := r.ReadAll()
	if err != nil {
		return nil, err
	}
	if len(recs) < 2 {
		return nil, nil
	}
	header := recs[0]
	header[0] = strings.TrimPrefix(header[0], "\ufeff")
	out := make([]sheetRow, 0, len(recs)-1)
	for _, rec := range recs[1:] {
		m := sheetRow{}
		for i, h := range header {
			if i < len(rec) {
				m[h] = rec[i]
			}
		}
		out = append(out, m)
	}
	return out, nil
}

// writeSheet writes the sheet atomically with a UTF-8 BOM and CRLF, matching
// the format of the sheets it replaces.
func writeSheet(path string, cols []string, rows []sheetRow) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err := f.Write([]byte{0xEF, 0xBB, 0xBF}); err != nil {
		f.Close()
		return err
	}
	w := csv.NewWriter(f)
	w.UseCRLF = true
	if err := w.Write(cols); err != nil {
		f.Close()
		return err
	}
	for _, r := range rows {
		rec := make([]string, len(cols))
		for i, c := range cols {
			rec[i] = r[c]
		}
		if err := w.Write(rec); err != nil {
			f.Close()
			return err
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// backupSheet copies an existing sheet into <sheet>-backups\ before a rewrite.
func backupSheet(path string) error {
	if _, err := os.Stat(path); err != nil {
		return nil
	}
	base := strings.TrimSuffix(filepath.Base(path), ".csv")
	bakDir := filepath.Join(filepath.Dir(path), base+"-backups")
	if err := os.MkdirAll(bakDir, 0o755); err != nil {
		return err
	}
	bak := filepath.Join(bakDir, base+"-"+time.Now().Format("20060102-150405")+".csv")
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return os.WriteFile(bak, data, 0o644)
}

// ---------------------------------------------------------------------------
// triage-sheet
// ---------------------------------------------------------------------------

func cmdTriageSheet(flags map[string]string) error {
	dir := flags["dir"]
	if dir == "" {
		return fmt.Errorf("--dir DIR is required")
	}
	_, allowEmpty := flags["allow-empty"]
	//padBefore, padAfter := 10, 20
	padBefore := 10
	if v, err := strconv.Atoi(flags["pad-before"]); err == nil && v >= 0 {
		padBefore = v
	}
	//if v, err := strconv.Atoi(flags["pad-after"]); err == nil && v >= 0 {
	//	padAfter = v
	//}
	csvPath := filepath.Join(dir, "out", "triage.csv")

	if err := backupSheet(csvPath); err != nil {
		return err
	}
	old, err := readSheet(csvPath)
	if err != nil {
		return err
	}
	if len(old) > 0 {
		fmt.Printf("loaded %d row(s) from existing sheet\n", len(old))
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	packs := map[string]string{}
	mp3Present := map[string]bool{}
	var stems []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		switch {
		case strings.HasSuffix(name, ".stt.json"):
			stem := strings.TrimSuffix(name, ".stt.json")
			packs[stem] = filepath.Join(dir, name)
			stems = append(stems, stem)
		case strings.HasSuffix(strings.ToLower(name), ".mp3"):
			mp3Present[strings.TrimSuffix(name, filepath.Ext(name))] = true
		}
	}
	sort.Strings(stems)

	oldByKey := map[string]sheetRow{}
	for _, o := range old {
		oldByKey[o["pack"]+"|"+o["span"]] = o
	}

	var active []sheetRow
	var flaggedNoSpans []string
	carried := 0

	for _, stem := range stems {
		p, err := pack.Load(packs[stem])
		if err != nil {
			return fmt.Errorf("%s: %w", stem, err)
		}
		if p.Loop == nil || len(p.Loop.Spans) == 0 {
			if p.Loop != nil && p.Loop.Flagged {
				flaggedNoSpans = append(flaggedNoSpans, stem)
			}
			continue
		}
		audio := "absent"
		if mp3Present[stem] {
			audio = "present"
		}
		mp3Path := filepath.Join(dir, p.Source.File)

		for n, sp := range p.Loop.Spans {
			phrase := ""
			for i := range p.Transcript.Segments {
				if p.Transcript.Segments[i].Start >= sp.Start {
					words := strings.Fields(p.Transcript.Segments[i].Text)
					if len(words) > 6 {
						words = words[:6]
					}
					phrase = strings.Join(words, " ")
					break
				}
			}
			vStart := int(math.Max(0, sp.Start-float64(padBefore)))
			//vStop := int(sp.End + float64(padAfter))
			//vlcCmd := fmt.Sprintf(`& "%s" --start-time=%d --stop-time=%d "%s"`,
			//vlcExePath(), vStart, vStop, mp3Path)
			vlcCmd := fmt.Sprintf(`& "%s" --start-time=%d "%s"`,
				vlcExePath(), vStart, mp3Path)

			r := sheetRow{
				"row": "", "pack": stem, "span": strconv.Itoa(n + 1),
				"start_s": round1(sp.Start), "end_s": round1(sp.End),
				"dur_s": round1(sp.End - sp.Start),
				"start": minSecLabel(sp.Start), "end": minSecLabel(sp.End),
				"wpm": fnum(sp.WordsPerMin), "density": fnum(sp.Density),
				"trigger": sp.Trigger, "model": p.Model.Name,
				"context": psBool(p.Run.ConditionOnPreviousText),
				"flagged": psBool(p.Loop.Flagged), "pack_density": fnum(p.Loop.Density),
				"loop_count":  strconv.Itoa(p.Loop.Count),
				"rep_seconds": fnum(p.Statistics.RepetitionSeconds),
				"mean_conf":   fnum(p.Statistics.MeanTokenConfidence),
				"low_conf":    strconv.Itoa(p.Statistics.LowConfidenceTokens),
				"decision":    "", "note": "", "status": "", "audio": audio,
				"status_utc": "", "now_spans": "", "now_density": "",
				"vlc": vlcCmd, "vim_search": phrase,
			}
			if o, ok := oldByKey[stem+"|"+r["span"]]; ok {
				if o["decision"] != "" {
					r["decision"] = o["decision"]
					carried++
				}
				if o["note"] != "" {
					r["note"] = o["note"]
				}
				if o["status"] == "accepted" {
					r["status"] = "accepted"
				}
			}
			active = append(active, r)
		}
	}

	// Freeze rows whose span is no longer active.
	stamp := time.Now().UTC().Format("20060102150405")
	var frozen []sheetRow
	for _, o := range old {
		key := o["pack"] + "|" + o["span"]
		stillActive := false
		for _, r := range active {
			if r["pack"]+"|"+r["span"] == key {
				stillActive = true
				break
			}
		}
		if stillActive {
			continue
		}
		audio := "absent"
		if mp3Present[o["pack"]] {
			audio = "present"
		}
		status, statusUtc, ns, nd := o["status"], o["status_utc"], o["now_spans"], o["now_density"]
		if _, present := packs[o["pack"]]; present {
			if status != "resolved" && status != "removed" {
				status, statusUtc = "resolved", stamp
				ns, nd = "0", "0"
				if pp, err := pack.Load(packs[o["pack"]]); err == nil && pp.Loop != nil {
					ns, nd = strconv.Itoa(len(pp.Loop.Spans)), fnum(pp.Loop.Density)
				}
			}
		} else if status != "resolved" && status != "removed" {
			status, statusUtc, ns, nd = "removed", stamp, "", ""
		}
		fr := sheetRow{}
		for _, c := range triageColumns {
			fr[c] = o[c]
		}
		fr["row"], fr["audio"], fr["status"], fr["status_utc"] = "", audio, status, statusUtc
		fr["now_spans"], fr["now_density"] = ns, nd
		frozen = append(frozen, fr)
	}

	sort.Slice(active, func(i, j int) bool {
		a, b := active[i], active[j]
		if a["flagged"] != b["flagged"] {
			return a["flagged"] == "True"
		}
		pa, _ := strconv.ParseFloat(a["pack_density"], 64)
		pb, _ := strconv.ParseFloat(b["pack_density"], 64)
		if pa != pb {
			return pa > pb
		}
		da, _ := strconv.ParseFloat(a["density"], 64)
		db, _ := strconv.ParseFloat(b["density"], 64)
		if da != db {
			return da > db
		}
		if a["pack"] != b["pack"] {
			return a["pack"] < b["pack"]
		}
		sa, _ := strconv.Atoi(a["span"])
		sb, _ := strconv.Atoi(b["span"])
		return sa < sb
	})
	for i := range active {
		active[i]["row"] = strconv.Itoa(i + 1)
	}
	sort.Slice(frozen, func(i, j int) bool {
		if (frozen[i]["status"] == "resolved") != (frozen[j]["status"] == "resolved") {
			return frozen[i]["status"] == "resolved"
		}
		if frozen[i]["pack"] != frozen[j]["pack"] {
			return frozen[i]["pack"] < frozen[j]["pack"]
		}
		return frozen[i]["span"] < frozen[j]["span"]
	})

	if len(active) == 0 && len(old) > 0 && !allowEmpty {
		return fmt.Errorf("refusing to rewrite %s: old sheet has %d row(s) but rebuild found no active spans (pass --allow-empty if intended)",
			csvPath, len(old))
	}

	resolved, removed := 0, 0
	for _, f := range frozen {
		switch f["status"] {
		case "resolved":
			resolved++
		case "removed":
			removed++
		}
	}
	fmt.Printf("active rows: %d  frozen rows: %d  carried decisions: %d (resolved=%d, removed=%d)\n",
		len(active), len(frozen), carried, resolved, removed)
	if len(flaggedNoSpans) > 0 {
		fmt.Printf("WARNING: %d pack(s) flagged but with no spans (not in sheet): %s\n",
			len(flaggedNoSpans), strings.Join(flaggedNoSpans, ", "))
	}

	if len(active) > 0 {
		tw := tabwriter.NewWriter(os.Stdout, 2, 8, 1, ' ', 0)
		fmt.Fprintln(tw, "row\tpack\tspan\tstart\tend\tdur_s\twpm\ttrigger\tdensity\tctx\taudio\tstatus\tdecision")
		for _, r := range active {
			name := r["pack"]
			if len(name) > 55 {
				name = name[:52] + "..."
			}
			ctx := r["context"]
			if ctx == "True" {
				ctx = "on"
			} else {
				ctx = "off"
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n",
				r["row"], name, r["span"], r["start"], r["end"], r["dur_s"], r["wpm"],
				r["trigger"], r["density"], ctx, r["audio"], r["status"], r["decision"])
		}
		tw.Flush()
	}

	all := make([]sheetRow, 0, len(active)+len(frozen))
	all = append(all, active...)
	all = append(all, frozen...)
	if len(all) > 0 {
		if err := writeSheet(csvPath, triageColumns, all); err != nil {
			return err
		}
		info, err := os.Stat(csvPath)
		if err != nil {
			return err
		}
		fmt.Printf("wrote %s (%d bytes)\n", csvPath, info.Size())
	} else {
		fmt.Println("no rows - not writing CSV")
	}
	return nil
}

// ---------------------------------------------------------------------------
// corrections-sheet
// ---------------------------------------------------------------------------

func cmdCorrectionsSheet(flags map[string]string) error {
	dir := flags["dir"]
	if dir == "" {
		return fmt.Errorf("--dir DIR is required")
	}
	_, allowEmpty := flags["allow-empty"]
	contextWords := 20
	if v, err := strconv.Atoi(flags["context-words"]); err == nil && v > 0 {
		contextWords = v
	}
	csvPath := filepath.Join(dir, "out", "corrections.csv")

	if err := backupSheet(csvPath); err != nil {
		return err
	}
	old, err := readSheet(csvPath)
	if err != nil {
		return err
	}
	if len(old) > 0 {
		fmt.Printf("loaded %d row(s) from existing sheet\n", len(old))
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	var stems []string
	packs := map[string]string{}
	mp3Present := map[string]bool{}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		switch {
		case strings.HasSuffix(name, ".stt.json"):
			stem := strings.TrimSuffix(name, ".stt.json")
			packs[stem] = filepath.Join(dir, name)
			stems = append(stems, stem)
		case strings.HasSuffix(strings.ToLower(name), ".mp3"):
			mp3Present[strings.TrimSuffix(name, filepath.Ext(name))] = true
		}
	}
	sort.Strings(stems)

	oldByKey := map[string]sheetRow{}
	for _, o := range old {
		oldByKey[o["pack"]+"|"+o["segment"]+"|"+o["rule"]] = o
	}

	var active []sheetRow
	for _, stem := range stems {
		p, err := pack.Load(packs[stem])
		if err != nil {
			return fmt.Errorf("%s: %w", stem, err)
		}
		if len(p.Corrections.Applied) == 0 {
			continue
		}
		audio := "absent"
		if mp3Present[stem] {
			audio = "present"
		}
		segs := p.Transcript.Segments
		for _, a := range p.Corrections.Applied {
			idx := a.Segment
			if idx < 0 || idx >= len(segs) {
				idx = 0
			}
			seg := segs[idx]

			lo := idx - 1
			if lo < 0 {
				lo = 0
			}
			hi := idx + 1
			if hi > len(segs)-1 {
				hi = len(segs) - 1
			}
			parts := make([]string, 0, hi-lo+1)
			for i := lo; i <= hi; i++ {
				parts = append(parts, segs[i].Text)
			}
			text := strings.Join(parts, " ")
			ctxText := text
			if pos := strings.Index(text, a.To); pos >= 0 {
				half := contextWords * 9
				startChar := pos - half
				if startChar < 0 {
					startChar = 0
				}
				endChar := pos + len(a.To) + half
				if endChar > len(text) {
					endChar = len(text)
				}
				for startChar > 0 && !utf8.RuneStart(text[startChar]) {
					startChar--
				}
				for endChar < len(text) && !utf8.RuneStart(text[endChar]) {
					endChar++
				}
				ctxText = text[startChar:endChar]
			}

			vStart := int(math.Max(0, seg.Start-10))
			vStop := int(seg.Start + 40)
			vlcCmd := fmt.Sprintf(`& "%s" --start-time=%d --stop-time=%d "%s"`,
				vlcExePath(), vStart, vStop, filepath.Join(dir, stem+".mp3"))

			r := sheetRow{
				"row": "", "pack": stem, "segment": strconv.Itoa(a.Segment),
				"start_s": round1(seg.Start), "start": minSecLabel(seg.Start),
				"manual": psBool(strings.HasPrefix(a.Rule, "manual:")),
				"from":   a.From, "to": a.To, "rule": a.Rule,
				"context": ctxText, "audio": audio,
				"status": "", "note": "", "vlc": vlcCmd,
			}
			active = append(active, r)
		}
	}

	// Carry human columns forward, keyed by pack|segment|rule.
	carried := 0
	for _, r := range active {
		key := r["pack"] + "|" + r["segment"] + "|" + r["rule"]
		if o, ok := oldByKey[key]; ok {
			if o["status"] != "" {
				r["status"] = o["status"]
				carried++
			}
			r["note"] = o["note"]
		}
	}

	// Freeze rows no longer active as status=removed.
	var frozen []sheetRow
	for _, o := range old {
		key := o["pack"] + "|" + o["segment"] + "|" + o["rule"]
		stillActive := false
		for _, r := range active {
			if r["pack"]+"|"+r["segment"]+"|"+r["rule"] == key {
				stillActive = true
				break
			}
		}
		if stillActive {
			continue
		}
		fr := sheetRow{}
		for _, c := range correctionsColumns {
			fr[c] = o[c]
		}
		fr["row"], fr["audio"], fr["status"], fr["vlc"] = "", "absent", "removed", ""
		frozen = append(frozen, fr)
	}

	sort.Slice(active, func(i, j int) bool {
		a, b := active[i], active[j]
		if (a["status"] == "") != (b["status"] == "") {
			return a["status"] == ""
		}
		if a["pack"] != b["pack"] {
			return a["pack"] < b["pack"]
		}
		sa, _ := strconv.Atoi(a["segment"])
		sb, _ := strconv.Atoi(b["segment"])
		return sa < sb
	})
	for i := range active {
		active[i]["row"] = strconv.Itoa(i + 1)
	}

	if len(active) == 0 && len(old) > 0 && !allowEmpty {
		return fmt.Errorf("refusing to rewrite %s: no active rows but the old sheet has %d (pass --allow-empty if intended)",
			csvPath, len(old))
	}

	fmt.Printf("active rows: %d  carried status: %d  frozen: %d\n", len(active), carried, len(frozen))

	if len(active) > 0 {
		tw := tabwriter.NewWriter(os.Stdout, 2, 8, 1, ' ', 0)
		fmt.Fprintln(tw, "row\tpack\tseg\tstart\tfrom\tto\tstatus")
		for _, r := range active {
			name := r["pack"]
			if len(name) > 40 {
				name = name[:37] + "..."
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n",
				r["row"], name, r["segment"], r["start"], r["from"], r["to"], r["status"])
		}
		tw.Flush()
	}

	all := make([]sheetRow, 0, len(active)+len(frozen))
	all = append(all, active...)
	all = append(all, frozen...)
	if len(all) > 0 {
		if err := writeSheet(csvPath, correctionsColumns, all); err != nil {
			return err
		}
		info, err := os.Stat(csvPath)
		if err != nil {
			return err
		}
		fmt.Printf("wrote %s (%d bytes)\n", csvPath, info.Size())
	} else {
		fmt.Println("no rows - not writing CSV")
	}
	return nil
}
