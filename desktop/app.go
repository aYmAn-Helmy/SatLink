package main

import (
	"context"
	"crypto/rand"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

//go:embed ui
var assets embed.FS

type dict map[string]any
type prefs struct {
	IP          string            `json:"ip"`
	UID         string            `json:"uid"`
	ModeVersion int               `json:"modeVersion"`
	Follow      bool              `json:"follow"`
	Save        bool              `json:"save"`
	Volume      float64           `json:"volume"`
	Favorites   map[string]bool   `json:"favorites"`
	Links       map[string]string `json:"links"`
}
type cmd struct {
	Freq, Rate, Angle int
	West              bool
	Pol               string
	Action            string  `json:"action"`
	IP                string  `json:"ip"`
	ID                string  `json:"id"`
	Direct            bool    `json:"direct"`
	Tune              bool    `json:"tune"`
	Fresh             bool    `json:"fresh"`
	Track             int     `json:"track"`
	On                bool    `json:"on"`
	Volume            float64 `json:"volume"`
	Gen               int     `json:"gen"`
}
type app struct {
	base         string
	cfg          prefs
	mu           sync.Mutex
	dev          *receiver
	gen          int
	tab          tables
	current      string
	stored       []channel
	pool         []channel
	seen         map[string]bool
	pages, empty int
	deck         *player
	beat         atomic.Int64
	stopped      atomic.Bool
	dial         func(context.Context, string, time.Duration) (net.Conn, error)
}

func newApp(dir, ffmpeg string) *app {
	os.MkdirAll(dir, 0700)
	a := &app{base: dir, deck: &player{exe: ffmpeg}}
	a.cfg = prefs{Volume: 0.75}
	b, _ := os.ReadFile(filepath.Join(dir, "settings.json"))
	json.Unmarshal(b, &a.cfg)
	if a.cfg.ModeVersion == 0 {
		a.cfg.Follow = false
		a.cfg.ModeVersion = 1
	}
	if !regexp.MustCompile("^[0-9a-f:-]{54}$").MatchString(a.cfg.UID) {
		a.cfg.UID = identity()
	}
	if a.cfg.Favorites == nil {
		a.cfg.Favorites = map[string]bool{}
	}
	if a.cfg.Links == nil || !a.cfg.Save {
		a.cfg.Links = map[string]string{}
	}
	if !privateIP(a.cfg.IP) {
		a.cfg.IP = ""
	}
	a.touch()
	return a
}
func (a *app) touch() { a.beat.Store(time.Now().Unix()) }
func (a *app) write(name string, data any) error {
	b, e := json.Marshal(data)
	if e != nil {
		return e
	}
	f := filepath.Join(a.base, name)
	if e = os.WriteFile(f+".tmp", b, 0600); e == nil {
		e = os.Rename(f+".tmp", f)
	}
	if e != nil {
		log.Println("Could not save local settings")
		return errors.New("تعذّر حفظ البيانات على الكمبيوتر.")
	}
	return nil
}
func (a *app) save() error { return a.write("settings.json", &a.cfg) }
func (a *app) snapshot() dict {
	return dict{"ip": a.cfg.IP, "volume": a.cfg.Volume, "follow": a.cfg.Follow, "save": a.cfg.Save, "favorites": a.cfg.Favorites, "gen": a.gen, "connected": a.dev != nil, "engine": a.deck.exe != ""}
}
func (a *app) disconnect() {
	was := a.deck.stop()
	if a.dev != nil {
		if was {
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			a.dev.ask(ctx, 1012, "")
			cancel()
		}
		a.dev.close()
	}
	a.dev = nil
	a.tab = tables{}
	a.current = ""
	a.pool = nil
	a.stored = nil
	a.gen++
}
func (a *app) openReceiver(ctx context.Context, ip string) (*receiver, string, error) {
	return a.pair(ctx, ip, a.dial)
}
func (a *app) pair(ctx context.Context, ip string, dial func(context.Context, string, time.Duration) (net.Conn, error)) (*receiver, string, error) {
	if !privateIP(ip) {
		return nil, "", errors.New("اكتب عنوان IPv4 محليًا للرسيفر مثل 192.168.1.25.")
	}
	r := &receiver{ip: ip, uid: a.cfg.UID, dial: dial}
	id, e := r.current(ctx)
	if id == "" && ctx.Err() == nil {
		txt, err := r.ask(ctx, 0, pageRequest(0))
		if err != nil || len(parseChannels(txt, 0, tables{})) == 0 {
			r.close()
			if e != nil {
				return nil, "", e
			}
			return nil, "", errInvalid
		}
	}
	if ctx.Err() != nil {
		r.close()
		return nil, "", ctx.Err()
	}
	return r, id, nil
}

// Search only for this receiver's service on the current private LAN.
func lanAddresses() []string {
	interfaces, _ := net.Interfaces()
	type candidate struct {
		v     netip.Prefix
		score int
	}
	var subnets []candidate
	for _, ifc := range interfaces {
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagLoopback != 0 || ifc.Flags&net.FlagPointToPoint != 0 {
			continue
		}
		list, _ := ifc.Addrs()
		for _, ad := range list {
			p, e := netip.ParsePrefix(ad.String())
			if e != nil || !p.Addr().Is4() || !p.Addr().IsPrivate() || p.Bits() > 30 {
				continue
			}
			score := 1
			name := strings.ToLower(ifc.Name)
			if strings.HasPrefix(p.Addr().String(), "192.168.") {
				score += 2
			}
			if strings.Contains(name, "wi-fi") || strings.Contains(name, "wlan") || strings.Contains(name, "ethernet") {
				score += 2
			}
			if strings.Contains(name, "vethernet") || strings.Contains(name, "virtual") || strings.Contains(name, "vmware") || strings.Contains(name, "hyper-v") || strings.Contains(name, "vpn") || strings.Contains(name, "docker") {
				continue
			}
			subnets = append(subnets, candidate{p, score})
		}
	}
	sort.SliceStable(subnets, func(i, j int) bool { return subnets[i].score > subnets[j].score })
	if len(subnets) == 0 {
		return nil
	}
	p := subnets[0].v
	four := p.Addr().As4()
	out := []string{}
	for i := 1; i < 255; i++ {
		four[3] = byte(i)
		ip := netip.AddrFrom4(four)
		if ip != p.Addr() && ip != p.Masked().Addr() && p.Contains(ip) && p.Contains(ip.Next()) {
			out = append(out, ip.String())
		}
	}
	return out
}
func (a *app) discover(ctx context.Context) (*receiver, string, error) {
	return a.findReceiver(ctx, lanAddresses(), dialReceiver)
}
func (a *app) findReceiver(ctx context.Context, ips []string, dial func(context.Context, string, time.Duration) (net.Conn, error)) (*receiver, string, error) {
	if len(ips) == 0 {
		return nil, "", errors.New("لم أجد شبكة محلية. اتصل بالراوتر أو اكتب عنوان الرسيفر يدويًا.")
	}
	ctx, cancel := context.WithTimeout(ctx, 24*time.Second)
	defer cancel()
	jobs := make(chan string, len(ips))
	type candidate struct {
		ip   string
		conn net.Conn
	}
	hits := make(chan candidate)
	for _, ip := range ips {
		if privateIP(ip) {
			jobs <- ip
		}
	}
	close(jobs)
	var wg sync.WaitGroup
	for i := 0; i < 14; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for ip := range jobs {
				if ctx.Err() != nil {
					return
				}
				c, e := dial(ctx, ip, 420*time.Millisecond)
				if e != nil {
					continue
				}
				select {
				case hits <- candidate{ip, c}:
				case <-ctx.Done():
					c.Close()
					return
				}
			}
		}()
	}
	go func() { wg.Wait(); close(hits) }()
	for h := range hits {
		if ctx.Err() != nil {
			h.conn.Close()
			break
		}
		// Keep the first connection. A second socket can displace a pending handshake.
		first := h.conn
		r, id, e := a.pair(ctx, h.ip, func(ctx context.Context, ip string, timeout time.Duration) (net.Conn, error) {
			if first != nil {
				c := first
				first = nil
				return c, nil
			}
			return dial(ctx, ip, timeout)
		})
		if first != nil {
			first.Close()
		}
		if e == nil {
			r.dial = dial
			return r, id, nil
		}
	}
	return nil, "", errors.New("لم أعثر على الرسيفر. تأكد أن الجهازين على نفس الراوتر، أو جرّب إدخال عنوان IP يدويًا.")
}
func (a *app) connect(ctx context.Context, ip string, automatic bool) (dict, error) {
	a.disconnect()
	var r *receiver
	var id string
	var err error
	if automatic {
		r, id, err = a.discover(ctx)
	} else {
		r, id, err = a.openReceiver(ctx, strings.TrimSpace(ip))
	}
	if err != nil {
		return nil, err
	}
	a.dev = r
	a.current = id
	if a.cfg.IP != r.ip {
		a.cfg.Links = map[string]string{}
	}
	a.cfg.IP = r.ip
	a.save()
	b, _ := os.ReadFile(filepath.Join(a.base, "channels-"+r.ip+".json"))
	json.Unmarshal(b, &a.stored)
	res := a.snapshot()
	res["id"] = id
	res["channels"] = a.stored
	return res, nil
}
func (a *app) scan(ctx context.Context, start bool) (dict, error) {
	if start {
		a.pool = nil
		a.seen = map[string]bool{}
		a.empty = 0
		a.pages = 0
		s, _ := a.dev.ask(ctx, 22, "")
		t, _ := a.dev.ask(ctx, 24, "")
		a.tab = catalog(s, t)
	}
	if a.seen == nil {
		return nil, errors.New("ابدأ تحديث قائمة القنوات أولًا.")
	}
	pos := a.pages * 100
	if pos >= 10000 {
		return nil, errInvalid
	}
	if a.pages > 0 && a.pages%6 == 0 && !a.deck.active() {
		a.dev.close()
	}
	txt, e := a.dev.ask(ctx, 0, pageRequest(pos))
	if e != nil {
		if len(a.pool) == 0 {
			return nil, e
		}
		rows := a.pool
		for _, c := range a.stored {
			if !a.seen[c.ID] {
				rows = append(rows, c)
			}
		}
		a.seen = nil
		if len(a.stored) == 0 && len(rows) > 0 {
			a.stored = rows
			a.write("channels-"+a.dev.ip+".json", rows)
		}
		return dict{"done": true, "incomplete": true, "channels": rows, "total": len(rows)}, nil
	}
	batch := []channel{}
	for _, row := range parseChannels(txt, pos, a.tab) {
		if !a.seen[row.ID] {
			a.seen[row.ID] = true
			a.pool = append(a.pool, row)
			batch = append(batch, row)
		}
	}
	a.pages++
	if len(batch) == 0 {
		a.empty++
	} else {
		a.empty = 0
	}
	done := a.empty >= 6 || a.pages >= 100
	res := dict{"done": done, "channels": batch, "total": len(a.pool), "page": a.pages}
	if done {
		a.seen = nil
		if len(a.pool) == 0 {
			return nil, errors.New("لم يرسل الرسيفر قائمة قنوات. افتح قناة فضائية وجرّب تحديث القائمة.")
		}
		sort.SliceStable(a.pool, func(i, j int) bool { return a.pool[i].Index < a.pool[j].Index })
		a.stored = a.pool
		a.write("channels-"+a.dev.ip+".json", a.stored)
		res["channels"] = a.stored
	}
	return res, nil
}
func (a *app) play(ctx context.Context, c cmd) (dict, error) {
	if !sidPattern.MatchString(c.ID) {
		return nil, errors.New("لم تصل بيانات القناة. اختر قناة من القائمة.")
	}
	if a.deck.exe == "" {
		return nil, errors.New("ملف تشغيل الفيديو غير موجود. فك ضغط المجلد بالكامل قبل تشغيل البرنامج.")
	}
	if c.Track < 0 || c.Track > 31 {
		return nil, errInvalid
	}
	r := a.dev
	old := a.deck.stop()
	if old {
		r.ask(ctx, 1012, "")
	}
	if c.Tune {
		_, e := r.ask(ctx, 1000, selectRequest(c.ID))
		if e != nil && e != errNoReply {
			return nil, e
		}
		// Some firmware changes the service just after acknowledging the command.
		for attempt := 0; attempt < 4; attempt++ {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(375 * time.Millisecond):
			}
			id, e := r.current(ctx)
			if id == c.ID || e != nil || id == "" {
				break
			}
		}
	}
	if c.Fresh {
		delete(a.cfg.Links, c.ID)
		if a.cfg.Save {
			a.save()
		}
	}
	target := ""
	saved := false
	if a.cfg.Save && !c.Fresh {
		if link := a.cfg.Links[c.ID]; link != "" {
			target, _ = resolveStream(link, r.ip)
			saved = target != ""
		}
	}
	if target == "" {
		ans, e := r.ask(ctx, 1009, playRequest(c.ID))
		if e != nil {
			return nil, e
		}
		raw := extractStream(ans)
		if raw == "" {
			if !old {
				r.ask(ctx, 1012, "")
			}
			time.Sleep(420 * time.Millisecond)
			ans, _ = r.ask(ctx, 1009, playRequest(c.ID))
			raw = extractStream(ans)
		}
		if raw == "" {
			return nil, errors.New("لم يُرسل الرسيفر رابط بث. أغلق أي مشغّل آخر وجرّب قناة مجانية.")
		}
		target, e = resolveStream(raw, r.ip)
		if e != nil {
			return nil, errors.New("عنوان البث الذي أرسله الرسيفر غير صالح.")
		}
	}
	a.current = c.ID
	token := a.deck.prepare(target, c.Track, c.Direct)
	return dict{"ticket": token, "saved": saved, "id": c.ID}, nil
}
func (a *app) do(ctx context.Context, c cmd) (dict, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	switch c.Action {
	case "init":
		return a.snapshot(), nil
	case "connect", "discover":
		return a.connect(ctx, c.IP, c.Action == "discover")
	case "disconnect":
		a.disconnect()
		return a.snapshot(), nil
	case "follow":
		a.cfg.Follow = c.On
		return nil, a.save()
	case "save":
		a.cfg.Save = c.On
		if !c.On {
			a.cfg.Links = map[string]string{}
		}
		return nil, a.save()
	case "volume":
		a.cfg.Volume = max(0, min(1, c.Volume))
		return nil, a.save()
	case "favorite":
		if !sidPattern.MatchString(c.ID) {
			return nil, errInvalid
		}
		if c.On {
			a.cfg.Favorites[c.ID] = true
		} else {
			delete(a.cfg.Favorites, c.ID)
		}
		return nil, a.save()
	}
	if a.dev == nil || a.gen != c.Gen {
		return nil, errOffline
	}
	switch c.Action {
	case "scan", "more":
		return a.scan(ctx, c.Action == "scan")
	case "current":
		id, e := a.dev.current(ctx)
		if e != nil {
			return nil, e
		}
		return dict{"id": id}, nil
	case "frequency":
		return a.tune(ctx, c)
	case "signal":
		s, e := a.dev.ask(ctx, 403, "")
		if e != nil {
			return nil, e
		}
		return dict{"value": parseSignal(s)}, nil
	case "epg":
		if !sidPattern.MatchString(c.ID) {
			return nil, errInvalid
		}
		s, e := a.dev.ask(ctx, 5, epgRequest(c.ID))
		if e != nil {
			return nil, e
		}
		return dict{"items": parseEPG(s, time.Now())}, nil
	case "quality":
		code := 405
		if c.On {
			code = 401
		}
		_, e := a.dev.ask(ctx, code, "")
		return dict{"code": code}, e
	case "play":
		return a.play(ctx, c)
	case "playing":
		if target := a.deck.getURL(c.ID); target != "" && a.cfg.Save && a.current != "" && a.cfg.Links[a.current] != target {
			a.cfg.Links[a.current] = target
			return nil, a.save()
		}
		return nil, nil
	case "stop":
		if a.deck.stop() {
			a.dev.ask(ctx, 1012, "")
		}
		a.current = ""
		return nil, nil
	}
	return nil, errInvalid
}
func randToken() string { var t [18]byte; rand.Read(t[:]); return hex.EncodeToString(t[:]) }
func sendJSON(w http.ResponseWriter, v any, err error) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if err != nil {
		json.NewEncoder(w).Encode(dict{"error": err.Error()})
		return
	}
	if v == nil {
		v = dict{"ok": true}
	}
	json.NewEncoder(w).Encode(v)
}
func (a *app) handler(host, prefix string) http.Handler {
	fs := http.FileServer(http.FS(assets))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; media-src 'self' blob:; img-src 'self' data:; frame-ancestors 'none'; object-src 'none'; base-uri 'none'")
		w.Header().Set("Cache-Control", "no-store")
		if r.Host != host || !strings.HasPrefix(r.URL.Path, prefix) {
			http.NotFound(w, r)
			return
		}
		if o := r.Header.Get("Origin"); o != "" && o != "http://"+host {
			http.Error(w, "Forbidden", 403)
			return
		}
		path := strings.TrimPrefix(r.URL.Path, prefix)
		switch {
		case r.Method == "POST" && path == "api":
			if r.Header.Get("X-UT4B") != "desktop" {
				http.Error(w, "Forbidden", 403)
				return
			}
			var c cmd
			if json.NewDecoder(io.LimitReader(r.Body, 16384)).Decode(&c) != nil {
				http.Error(w, "Invalid request", 400)
				return
			}
			a.touch()
			if c.Action == "heartbeat" {
				sendJSON(w, a.deck.info(), nil)
				return
			}
			if c.Action == "quit" {
				sendJSON(w, dict{"ok": true}, nil)
				a.stopped.Store(true)
				return
			}
			v, e := a.do(r.Context(), c)
			if e != nil && c.Action != "epg" && c.Action != "signal" {
				log.Printf("Action %s: %s", c.Action, e)
			}
			if v == nil {
				v = dict{"ok": true}
			}
			sendJSON(w, v, e)
		case r.Method == "GET" && strings.HasPrefix(path, "live/"):
			a.touch()
			a.deck.stream(w, r, strings.TrimPrefix(path, "live/"))
		case r.Method == "GET":
			if strings.Contains(path, "..") || strings.HasSuffix(path, "/") || strings.Contains(path, "\\") {
				http.NotFound(w, r)
				return
			}
			if path == "" {
				a.touch()
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				b, _ := assets.ReadFile("ui/index.html")
				w.Write(b)
				return
			}
			if strings.HasPrefix(path, "logos/") || strings.HasSuffix(path, ".woff2") {
				w.Header().Set("Cache-Control", "private, max-age=86400")
			}
			r.URL.Path = "/ui/" + path
			fs.ServeHTTP(w, r)
		default:
			http.Error(w, fmt.Sprint("Method not allowed"), 405)
		}
	})
}
