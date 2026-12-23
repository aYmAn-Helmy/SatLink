package main

import (
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
)

type obj map[string]string

func key(s string) string {
	return strings.ToLower(strings.ReplaceAll(strings.ReplaceAll(s, "_", ""), "-", ""))
}
func pick(o obj, names ...string) string {
	for _, name := range names {
		if v := strings.TrimSpace(o[key(name)]); v != "" && v != "null" {
			return v
		}
	}
	return ""
}
func num(s string) int { n, _ := strconv.Atoi(strings.TrimSuffix(strings.TrimSpace(s), "%")); return n }
func yes(s string) bool {
	switch strings.ToLower(s) {
	case "true", "1", "y", "yes", "on", "hd":
		return true
	}
	return false
}
func clean(s string) string {
	s = strings.Map(func(c rune) rune {
		if unicode.IsControl(c) || c == 0xfffd || c >= 0x202a && c <= 0x202e {
			return -1
		}
		return c
	}, s)
	r := []rune(strings.TrimSpace(s))
	if len(r) > 150 {
		r = r[:150]
	}
	return string(r)
}
func jsonTree(s string) any {
	i := strings.IndexAny(s, "[{")
	if i < 0 {
		return nil
	}
	dec := json.NewDecoder(strings.NewReader(s[i:]))
	dec.UseNumber()
	var x any
	if dec.Decode(&x) != nil {
		return nil
	}
	return x
}
func objects(s string) []obj {
	var out []obj
	var walk func(any, int)
	walk = func(t any, depth int) {
		if depth > 50 || len(out) > 32000 {
			return
		}
		switch x := t.(type) {
		case map[string]any:
			o := obj{}
			for k, y := range x {
				switch y.(type) {
				case string, bool, json.Number:
					o[key(k)] = fmt.Sprint(y)
				}
			}
			if len(o) > 0 {
				out = append(out, o)
			}
			for _, y := range x {
				walk(y, depth+1)
			}
		case []any:
			for _, y := range x {
				walk(y, depth+1)
			}
		}
	}
	if x := jsonTree(s); x != nil {
		walk(x, 0)
		return out
	}
	if i := strings.Index(s, "<"); i >= 0 {
		type node struct {
			tag    string
			fields obj
			txt    strings.Builder
		}
		var stack []*node
		dec := xml.NewDecoder(strings.NewReader(s[i:]))
		dec.Strict = false
		dec.CharsetReader = func(_ string, r io.Reader) (io.Reader, error) { return r, nil }
		for len(out) < 32000 && len(stack) < 100 {
			t, e := dec.Token()
			if e != nil {
				break
			}
			switch x := t.(type) {
			case xml.StartElement:
				n := &node{tag: key(x.Name.Local), fields: obj{}}
				for _, a := range x.Attr {
					n.fields[key(a.Name.Local)] = a.Value
				}
				stack = append(stack, n)
			case xml.CharData:
				if len(stack) > 0 {
					stack[len(stack)-1].txt.Write(x)
				}
			case xml.EndElement:
				if len(stack) == 0 {
					continue
				}
				n := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				if len(n.fields) > 0 {
					out = append(out, n.fields)
				}
				if v := strings.TrimSpace(n.txt.String()); v != "" && len(stack) > 0 {
					stack[len(stack)-1].fields[n.tag] = v
				}
			}
		}
	}
	return out
}

type sat struct {
	Name  string
	Angle int
	West  bool
}
type tp struct {
	Sat, Freq, SR int
	Pol           string
}
type tables struct {
	sats map[int]sat
	tps  map[int]tp
}

func catalog(s, t string) tables {
	tab := tables{map[int]sat{}, map[int]tp{}}
	for _, o := range objects(s) {
		if i := pick(o, "SatIndex"); i != "" {
			tab.sats[num(i)] = sat{clean(pick(o, "SatName", "Name")), num(pick(o, "SatAngle")), pick(o, "SatDir") == "1"}
		}
	}
	for _, o := range objects(t) {
		if i := pick(o, "TPIndex"); i != "" {
			tab.tps[num(i)] = tp{num(pick(o, "SatIndex")), mhz(pick(o, "Freq")), mhz(pick(o, "SR")), pol(pick(o, "Pol"))}
		}
	}
	return tab
}
func pol(s string) string {
	switch strings.ToUpper(s) {
	case "H", "0", "HOR", "HORIZONTAL":
		return "H"
	case "V", "1", "VER", "VERTICAL":
		return "V"
	}
	return ""
}
func mhz(s string) int {
	n := num(s)
	if n > 100000 {
		n /= 1000
	}
	return n
}

type channel struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Index     int    `json:"n"`
	HD        bool   `json:"hd,omitempty"`
	Radio     bool   `json:"radio,omitempty"`
	Scrambled bool   `json:"scrambled,omitempty"`
	Sat       string `json:"sat,omitempty"`
	Freq      int    `json:"freq,omitempty"`
	SR        int    `json:"sr,omitempty"`
	Pol       string `json:"pol,omitempty"`
	Logo      string `json:"logo,omitempty"`
}

func (t tables) decorate(c *channel) {
	if len(c.ID) != 14 {
		return
	}
	tp, ok := t.tps[num(c.ID[4:9])]
	var a sat
	found := false
	if ok {
		c.Freq = tp.Freq
		c.Pol = tp.Pol
		c.SR = tp.SR
		a, found = t.sats[tp.Sat]
	}
	if !found {
		a, found = t.sats[num(c.ID[:4])]
	}
	if !found {
		return
	}
	if a.Name != "" {
		c.Sat = a.Name
	}
	ang := a.Angle
	if a.West {
		ang = (3600 - ang) % 3600
	}
	if c.Freq == 0 {
		return
	}
	for _, d := range []int{0, -1, 1, -2, 2} {
		base := fmt.Sprintf("%d_%d_%d.webp", ang, c.Freq+d, num(c.ID[9:]))
		if f, e := assets.Open("ui/logos/" + base); e == nil {
			f.Close()
			c.Logo = base
			break
		}
	}
}

var idHint = regexp.MustCompile(`(?i)(?:service_?id|program_?id)["':=\s>]+([0-9]{4,20})`)
var nameHint = regexp.MustCompile(`(?i)(?:service_?name|channel_?name|name)["':=\s>]+([^"<\r\n,}]{1,100})`)

func parseChannels(text string, from int, tab tables) []channel {
	out := []channel{}
	seen := map[string]bool{}
	add := func(o obj) {
		id := pick(o, "serviceid", "programid", "sid")
		if !sidPattern.MatchString(id) || seen[id] {
			return
		}
		seen[id] = true
		name := clean(pick(o, "ServiceName", "name", "ChannelName", "ProgName", "title", "displayName"))
		if name == "" {
			name = id
		}
		ix := num(pick(o, "serviceindex", "index", "lcn"))
		if ix < 1 {
			ix = from + len(out) + 1
		}
		c := channel{ID: id, Name: name, Index: ix, HD: yes(pick(o, "hd", "ishd")), Radio: yes(pick(o, "radio", "isradio")), Scrambled: yes(pick(o, "scramble", "scrambled")), Sat: clean(pick(o, "SatName", "SatelliteName")), Freq: mhz(pick(o, "frequency", "freq")), Pol: pol(pick(o, "pol")), SR: mhz(pick(o, "sr", "symbolrate"))}
		tab.decorate(&c)
		out = append(out, c)
	}
	for _, o := range objects(text) {
		add(o)
	}
	if len(out) == 0 {
		matches := idHint.FindAllStringSubmatchIndex(text, 500)
		for i, m := range matches {
			end := len(text)
			if i+1 < len(matches) {
				end = matches[i+1][0]
			}
			name := ""
			if n := nameHint.FindStringSubmatch(text[m[1]:end]); len(n) > 1 {
				name = n[1]
			}
			add(obj{"serviceid": text[m[2]:m[3]], "name": name})
		}
	}
	return out
}

type signal struct {
	Strength int    `json:"strength"`
	Quality  int    `json:"quality"`
	Freq     int    `json:"freq"`
	SR       int    `json:"sr"`
	Pol      string `json:"pol"`
	Sat      string `json:"sat"`
}

var measure = regexp.MustCompile(`(?i)(strength|quality)["\s:=><']+([0-9]{1,3})`)

func parseSignal(s string) signal {
	o := obj{}
	for _, a := range objects(s) {
		for k, v := range a {
			if o[k] == "" {
				o[k] = v
			}
		}
	}
	for _, m := range measure.FindAllStringSubmatch(s, 4) {
		o[key(m[1])] = m[2]
	}
	pct := func(k ...string) int {
		a := pick(o, k...)
		x, e := strconv.Atoi(strings.TrimSuffix(a, "%"))
		if e != nil || x < 0 {
			return -1
		}
		return min(100, x)
	}
	return signal{pct("strength", "signalstrength", "signal", "level", "s"), pct("quality", "signalquality", "snr", "q"), mhz(pick(o, "cur_tuned_freq", "cur_tuned_frequency", "current_frequency", "frequency", "freq", "transponder_frequency", "transponder_freq")), mhz(pick(o, "request_sym", "symbol_rate", "symb_rate", "current_symbol_rate", "sr")), pol(pick(o, "vertical_polor", "polarity", "polarization", "pol")), clean(pick(o, "satname", "satellite_name", "satellite", "current_satellite", "cur_satellite"))}
}

type programme struct {
	Title    string `json:"title"`
	Start    string `json:"start"`
	End      string `json:"end"`
	Now      bool   `json:"now"`
	Progress int    `json:"progress"`
}

func hhmm(s string) int {
	n, e := strconv.Atoi(strings.ReplaceAll(s, ":", ""))
	if e != nil || n < 0 || n%100 > 59 || n > 2400 {
		return -1
	}
	return n/100*60 + n%100
}
func parseEPG(s string, clock time.Time) []programme {
	type ep struct {
		from, to int
		name     string
	}
	var evs []ep
	root := jsonTree(s)
	if v, ok := root.([]any); ok && len(v) > 0 {
		root = v[0]
	}
	obj, _ := root.(map[string]any)
	result := []programme{}
	daily, _ := obj["daily_epg_list"].([]any)
	if len(daily) == 0 {
		return result
	}
	day, _ := daily[0].(map[string]any)
	events, _ := day["event_list"].([]any)
	phone := clock.Hour()*60 + clock.Minute()
	now, e := strconv.Atoi(fmt.Sprint(obj["current_epg_time"]))
	if e != nil || now < 0 {
		now = phone
	} else if now >= 1440 {
		now = hhmm(strconv.Itoa(now))
		if now < 0 {
			now = phone
		}
	}
	for _, raw := range events {
		a, _ := raw.(map[string]any)
		start := hhmm(fmt.Sprint(a["event_start_time"]))
		end := hhmm(fmt.Sprint(a["event_end_time"]))
		if start < 0 || end < 0 || start == end {
			continue
		}
		if end < start {
			end += 1440
			if now < end-1440 {
				start -= 1440
				end -= 1440
			}
		}
		title, _ := a["event_title"].(string)
		content, _ := a["event_content_list"].([]any)
		for _, it := range content {
			b, _ := it.(map[string]any)
			t, _ := b["event_title"].(string)
			if t != "" && (title == "" || fmt.Sprint(b["event_titile_lang_code"]) == "3") {
				title = t
			}
		}
		if title != "" {
			evs = append(evs, ep{start, end, clean(title)})
		}
	}
	sort.SliceStable(evs, func(i, j int) bool { return evs[i].from < evs[j].from })
	offset := int(math.Round(float64(phone-now)/30)) * 30
	display := func(m int) string { z := (m + offset + 2880) % 1440; return fmt.Sprintf("%02d:%02d", z/60, z%60) }
	for _, ev := range evs {
		if ev.to <= now {
			continue
		}
		result = append(result, programme{ev.name, display(ev.from), display(ev.to), ev.from <= now, max(0, min(100, (now-ev.from)*100/(ev.to-ev.from)))})
		if len(result) >= 8 {
			break
		}
	}
	return result
}
