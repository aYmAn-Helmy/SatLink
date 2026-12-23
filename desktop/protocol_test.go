package main

import (
	"bufio"
	"bytes"
	"compress/zlib"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func coded(code int, b []byte) []byte {
	var encoded bytes.Buffer
	z := zlib.NewWriter(&encoded)
	z.Write(b)
	z.Close()
	head := make([]byte, 16)
	copy(head, "GCDH")
	binary.LittleEndian.PutUint32(head[4:], uint32(encoded.Len()))
	binary.LittleEndian.PutUint32(head[8:], uint32(code))
	binary.LittleEndian.PutUint32(head[12:], uint32(len(b)))
	return append(head, encoded.Bytes()...)
}
func TestFields(t *testing.T) {
	if string(frame("سب")) != "Start0000004Endسب" {
		t.Fatal("frame length")
	}
	var f = append(coded(3, []byte("other")), coded(1009, []byte("ok"))...)
	b, match, all := unpack(f, 1009)
	if !match || !all || bestText(b) != "ok" {
		t.Fatal("coded")
	}
	if _, ok, _ := unpack(f[:len(f)-1], 1009); ok {
		t.Fatal("truncated")
	}
	data := "<R><service><ServiceID>00120000104850</ServiceID><ServiceName>القاهرة</ServiceName><HD>1</HD></service></R>"
	tab := catalog("[{\"SatName\":\"Nilesat\",\"SatIndex\":12,\"SatDir\":1,\"SatAngle\":70}]", "[{\"TPIndex\":1,\"SatIndex\":12,\"Freq\":10727,\"SR\":27500,\"POL\":0}]")
	cs := parseChannels(data, 0, tab)
	if len(cs) != 1 || cs[0].Name != "القاهرة" || !cs[0].HD || cs[0].Logo != "3530_10727_4850.webp" {
		t.Fatalf("metadata %+v", cs)
	}
	if parseSignal("{\"Quality\":85,\"Strength\":95}").Strength != 95 {
		t.Fatal("sig")
	}
	if len(identity()) != 54 {
		t.Fatal("uuid")
	}
	if currentID("{\"CurProgram\":\"x\",\"CurProgramId\":\"00120000104850\"}") != "00120000104850" {
		t.Fatal("id")
	}
	if bestText([]byte{0xc7, 0xe1, 0xda, 0xd1, 0xc8, 0xed, 0xc9}) != "العربية" {
		t.Fatal("arabic", bestText([]byte{0xc7, 0xe1, 0xda, 0xd1, 0xc8, 0xed, 0xc9}))
	}
	for _, v := range []string{"8.8.8.8", "::1", "127.0.0.1", "bad", "localhost", "192.168.0.100:80"} {
		if privateIP(v) {
			t.Fatal(v)
		}
	}
	for _, v := range []string{"/player.12345", "192.168.1.10:8085/player.12345", "http://127.0.0.1:8085/player.12345"} {
		u, err := resolveStream(extractStream(v), "192.168.1.2")
		if err != nil || u != "http://192.168.1.2:8085/player.12345" {
			t.Fatal(v, u, err)
		}
	}
}
func TestEPG(t *testing.T) {
	tm := time.Date(2026, 1, 1, 13, 20, 0, 0, time.UTC)
	g := parseEPG(fakeEPG, tm)
	if len(g) != 2 || !g[0].Now || g[0].Title != "النشرة" || g[0].Start != "13:00" || g[1].Title != "برنامج المساء" {
		t.Fatalf("%+v", g)
	}
}

const fakeEPG = "{\"current_epg_time\":800,\"daily_epg_list\":[{\"event_list\":[{\"event_start_time\":\"1300\",\"event_end_time\":\"1400\",\"event_content_list\":[{\"event_title\":\"News\"},{\"event_title\":\"النشرة\",\"event_titile_lang_code\":3}]},{\"event_start_time\":\"1400\",\"event_end_time\":\"1600\",\"event_content_list\":[{\"event_title\":\"برنامج المساء\"}]}]}]}"

type simulator struct {
	sid  atomic.Value
	fail atomic.Bool
}

func (s *simulator) dial(ctx context.Context, ip string, d time.Duration) (net.Conn, error) {
	a, c := net.Pipe()
	go func() {
		defer c.Close()
		r := bufio.NewReader(c)
		for {
			h := make([]byte, 15)
			if _, e := io.ReadFull(r, h); e != nil {
				return
			}
			if string(h[:5]) != "Start" || string(h[12:]) != "End" {
				return
			}
			n, _ := strconv.Atoi(string(h[5:12]))
			if n > 10000 {
				return
			}
			b := make([]byte, n)
			if _, e := io.ReadFull(r, b); e != nil {
				return
			}
			var q struct {
				Request   string
				FromIndex string
				Array     []map[string]string
			}
			json.Unmarshal(b, &q)
			code, _ := strconv.Atoi(q.Request)
			if strings.HasPrefix(string(b), "<?xml") && strings.Contains(string(b), "<data>TV Live</data><uuid>") {
				code = 998
			}
			res := "{}"
			switch code {
			case 0:
				rows := []dict{}
				if q.FromIndex == "0" {
					for i, name := range []string{"قناة الاختبار", "Test HD", "القناة الرياضية", "راديو القاهرة", "القناة الأولى", "قناة الأخبار", "سينما", "البرامج الثقافية"} {
						rows = append(rows, dict{"ServiceID": fmt.Sprintf("001200001%05d", 4850+i), "ServiceName": name, "ServiceIndex": i + 1, "HD": i % 2, "Radio": i == 3})
					}
				}
				p, _ := json.Marshal(dict{"channels": rows})
				res = string(p)
			case 22:
				res = "[{\"SatIndex\":12,\"SatName\":\"Nilesat 7°W\",\"SatAngle\":70,\"SatDir\":1}]"
			case 24:
				res = "[{\"TPIndex\":1,\"SatIndex\":12,\"Freq\":10727,\"SR\":27500,\"POL\":0}]"
			case 3:
				res = "{\"CurProgramId\":\"" + s.sid.Load().(string) + "\"}"
			case 1000:
				if len(q.Array) > 0 {
					s.sid.Store(q.Array[0]["ProgramId"])
				}
			case 1009:
				if s.fail.Load() {
					res = "{}"
				} else {
					res = "{\"PlayUrl\":\"/player.90386\"}"
				}
			case 5:
				res = fakeEPG
			case 403:
				res = "[{\"Strength\":\"87\",\"Quality\":74,\"cur_tuned_freq\":10727,\"request_sym\":27500,\"vertical_polor\":0}]"
			}
			resp := coded(code, []byte(res))
			if code == 1009 {
				resp = append(coded(26, []byte("{}")), resp...)
			}
			if _, e := c.Write(resp[:7]); e != nil {
				return
			}
			if _, e := c.Write(resp[7:]); e != nil {
				return
			}
		}
	}()
	return a, nil
}
func fakeApp(t *testing.T) (*app, *simulator) {
	a := newApp(t.TempDir(), engine())
	s := &simulator{}
	s.sid.Store("00120000104850")
	a.dial = s.dial
	t.Cleanup(func() { a.disconnect() })
	return a, s
}
func TestControl(t *testing.T) {
	a, s := fakeApp(t)
	ctx := context.Background()
	z, e := a.do(ctx, cmd{Action: "connect", IP: "192.168.1.22"})
	if e != nil || z["id"] != "00120000104850" {
		t.Fatal(z, e)
	}
	issue := func(c cmd) dict {
		c.Gen = a.gen
		x, e := a.do(ctx, c)
		if e != nil {
			t.Fatal(c.Action, e)
		}
		return x
	}
	x := issue(cmd{Action: "scan"})
	for x["done"] != true {
		x = issue(cmd{Action: "more"})
	}
	if len(a.stored) != 8 {
		t.Fatal(x)
	}
	target := a.stored[2].ID
	issue(cmd{Action: "favorite", ID: target, On: true})
	issue(cmd{Action: "save", On: true})
	before := s.sid.Load()
	issue(cmd{Action: "play", ID: target, Direct: true})
	if s.sid.Load() != before {
		t.Fatal("independent stream changed TV")
	}
	v := issue(cmd{Action: "play", ID: target, Tune: true})
	if s.sid.Load() != target || a.deck.getURL(v["ticket"].(string)) != "http://192.168.1.22:8085/player.90386" {
		t.Fatal("tune or url", v)
	}
	issue(cmd{Action: "playing", ID: v["ticket"].(string)})
	issue(cmd{Action: "stop"})
	if v = issue(cmd{Action: "play", ID: target}); v["saved"] != true {
		t.Fatal("cache")
	}
	issue(cmd{Action: "quality", On: true})
	if _, err := tunePacket(cmd{}); err == nil {
		t.Fatal("accepted invalid frequency")
	}
	request := cmd{Action: "frequency", Freq: 10727, Rate: 27500, Angle: 70, West: true, Pol: "H"}
	packet, err := tunePacket(request)
	if err != nil || !json.Valid([]byte(packet)) {
		t.Fatal("frequency request", packet)
	}
	issue(request)
	issue(cmd{Action: "quality", On: false})
	issue(cmd{Action: "stop"})
	issue(cmd{Action: "save", On: false})
	issue(cmd{Action: "disconnect"})
	next := newApp(a.base, engine())
	if !next.cfg.Favorites[target] || next.cfg.Save || len(next.cfg.Links) != 0 {
		t.Fatal("settings")
	}
}
func TestBoundary(t *testing.T) {
	a, _ := fakeApp(t)
	h := a.handler("127.0.0.1:9123", "/key/")
	for _, s := range []string{"http://evil.invalid/key/", "http://127.0.0.1:9123/", "http://127.0.0.1:9123/key/api"} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", s, nil)
		h.ServeHTTP(w, r)
		if w.Code < 400 {
			t.Fatal(s)
		}
	}
}
func TestLive(t *testing.T) {
	if os.Getenv("UT4B_E2E") == "" {
		t.Skip("interactive integration test")
	}
	a, s := fakeApp(t)
	data, e := os.ReadFile("../test/sample.ts")
	if e != nil {
		t.Fatal(e)
	}
	stream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/player.90386" || r.Header.Get("User-Agent") != "UT4B" {
			http.Error(w, "Bad request", 400)
			return
		}
		w.Header().Set("Content-Type", "video/mp2t")
		f := w.(http.Flusher)
		for r.Context().Err() == nil {
			for i := 0; i < len(data); i += 188 * 60 {
				if _, e := w.Write(data[i:min(len(data), i+188*60)]); e != nil {
					return
				}
				f.Flush()
				time.Sleep(47 * time.Millisecond)
			}
		}
	}))
	defer stream.Close()
	a.deck.client = receiverHTTP()
	a.deck.client.Transport.(*http.Transport).DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", stream.Listener.Addr().String())
	}
	ln, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	defer ln.Close()
	host := ln.Addr().String()
	h := a.handler(host, "/test/")
	mux := http.NewServeMux()
	mux.Handle("/", h)
	mux.HandleFunc("/remote", func(w http.ResponseWriter, r *http.Request) {
		id := r.URL.Query().Get("id")
		if regexp.MustCompile("^[0-9]{14}$").MatchString(id) {
			s.sid.Store(id)
		}
		s.fail.Store(r.URL.Query().Has("fail"))
	})
	server := http.Server{Handler: mux}
	go server.Serve(ln)
	defer server.Close()
	os.WriteFile("../test/address", []byte("http://"+host+"/test/"), 0600)
	deadline := time.Now().Add(15 * time.Minute)
	for !a.stopped.Load() && time.Now().Before(deadline) {
		time.Sleep(300 * time.Millisecond)
	}
	a.deck.stop()
}
func TestDecoder(t *testing.T) {
	if _, e := os.Stat("../test/sample.ts"); e != nil {
		t.Skip("local sample not supplied")
	}
	args := ffArgs(1)
	c := exec.Command(engine(), args...)
	f, _ := os.Open("../test/sample.ts")
	defer f.Close()
	c.Stdin = f
	var b bytes.Buffer
	c.Stderr = &b
	data, e := c.Output()
	if e != nil {
		t.Fatal(e, b.String())
	}
	if !bytes.Contains(data, []byte("moof")) || !bytes.Contains(data, []byte("avcC")) || !bytes.Contains(data, []byte("mp4a")) {
		t.Fatal("invalid fMP4")
	}
	p := &player{ticket: "abc"}
	p.listenLog(bytes.NewReader(b.Bytes()), "abc")
	if len(p.tracks) != 2 || p.tracks[0] != "ARA MP2" || p.tracks[1] != "ENG MP2" {
		t.Fatalf("Audio tracks %v, %s", p.tracks, b.String())
	}
	os.WriteFile("../test/decoder.mp4", data, 0600)
}
func TestPairing(t *testing.T) {
	a, s := fakeApp(t)
	var handshakes atomic.Int32
	r, id, err := a.findReceiver(context.Background(), []string{"192.168.1.21", "192.168.1.25", "192.168.1.40"}, func(ctx context.Context, ip string, d time.Duration) (net.Conn, error) {
		if ip != "192.168.1.25" {
			return nil, errOffline
		}
		handshakes.Add(1)
		return s.dial(ctx, ip, d)
	})
	if err != nil || r == nil || id != "00120000104850" || handshakes.Load() != 1 {
		t.Fatalf("pair %v %v %v", id, err, handshakes.Load())
	}
	r.close()
}
