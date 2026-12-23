package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"
)

type player struct {
	client                   *http.Client
	mu                       sync.Mutex
	exe, ticket, target, msg string
	direct                   bool
	track                    int
	tracks                   []string
	cancel                   context.CancelFunc
	done                     chan struct{}
	started                  bool
}

func (p *player) active() bool { p.mu.Lock(); defer p.mu.Unlock(); return p.ticket != "" }
func (p *player) prepare(url string, track int, direct bool) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.ticket = randToken()
	p.target = url
	p.track = track
	p.direct = direct
	p.msg = ""
	p.tracks = nil
	p.started = false
	return p.ticket
}
func (p *player) getURL(t string) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if t != p.ticket {
		return ""
	}
	return p.target
}
func (p *player) stop() bool {
	p.mu.Lock()
	old := p.ticket != ""
	if p.cancel != nil {
		p.cancel()
	}
	done := p.done
	p.cancel = nil
	p.done = nil
	p.started = false
	p.ticket = ""
	p.target = ""
	p.tracks = nil
	p.msg = ""
	p.mu.Unlock()
	if done != nil {
		select {
		case <-done:
		case <-time.After(900 * time.Millisecond):
		}
	}
	return old
}
func (p *player) info() dict {
	p.mu.Lock()
	defer p.mu.Unlock()
	return dict{"ticket": p.ticket, "tracks": append([]string{}, p.tracks...), "message": p.msg}
}
func (p *player) fail(t, s string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if t == p.ticket {
		p.msg = s
		log.Println("Playback:", s)
	}
}

var audioLine = regexp.MustCompile(`^\s*Stream #0:\d+(?:\[[^\]]*\])?(?:\(([^)]*)\))?: Audio: ([^ ,]+)`)

func (p *player) listenLog(stderr io.Reader, t string) {
	scanner := bufio.NewScanner(stderr)
	inInput := true
	for scanner.Scan() {
		line := scanner.Text()
		if strings.Contains(line, "Stream mapping:") || strings.HasPrefix(line, "Output #") {
			inInput = false
		}
		if inInput {
			if m := audioLine.FindStringSubmatch(line); len(m) > 0 {
				p.mu.Lock()
				if p.ticket == t && len(p.tracks) < 32 {
					p.tracks = append(p.tracks, strings.ToUpper(strings.TrimSpace(m[1]+" "+m[2])))
				}
				p.mu.Unlock()
			}
		}
	}
}
func ffArgs(track int) []string { return streamArgs(track, false) }
func streamArgs(track int, direct bool) []string {
	args := []string{"-hide_banner", "-nostdin", "-loglevel", "info", "-nostats", "-protocol_whitelist", "pipe", "-fflags", "+genpts+discardcorrupt", "-analyzeduration", "2000000", "-probesize", "4000000", "-f", "mpegts", "-scan_all_pmts", "1", "-i", "pipe:0", "-map", "0:V:0?", "-map", fmt.Sprintf("0:a:%d?", track), "-sn", "-dn", "-map_metadata", "-1"}
	if direct {
		args = append(args, "-c:v", "copy")
	} else {
		args = append(args,
			"-c:v", "libx264", "-threads", "4", "-preset", "ultrafast", "-tune", "zerolatency", "-vf", "yadif=deint=interlaced,scale=trunc(iw/2)*2:trunc(ih/2)*2,format=yuv420p", "-crf", "19", "-g", "25", "-bf", "0", "-profile:v", "main")
	}
	return append(args,
		"-c:a", "aac", "-ac", "2", "-ar", "48000", "-b:a", "160k", "-af", "aresample=async=1000:first_pts=0",
		"-max_interleave_delta", "500000", "-avoid_negative_ts", "make_zero", "-movflags", "+frag_keyframe+empty_moov+default_base_moof", "-frag_duration", "400000", "-flush_packets", "1", "-f", "mp4", "pipe:1")
}

type liveConn struct{ net.Conn }

func (c liveConn) Read(b []byte) (int, error) {
	c.SetReadDeadline(time.Now().Add(12 * time.Second))
	return c.Conn.Read(b)
}
func receiverHTTP() *http.Client {
	return &http.Client{
		Transport: &http.Transport{DisableKeepAlives: true, DisableCompression: true, ResponseHeaderTimeout: 9 * time.Second, TLSHandshakeTimeout: 6 * time.Second,
			DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
				c, e := (&net.Dialer{Timeout: 4 * time.Second}).DialContext(ctx, "tcp4", address)
				if e != nil {
					return nil, e
				}
				return liveConn{c}, nil
			}},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > 3 || req.URL.User != nil || req.URL.Hostname() != via[0].URL.Hostname() || req.URL.Port() == "20000" || (req.URL.Scheme != "http" && req.URL.Scheme != "https") {
				return errors.New("redirect refused")
			}
			return nil
		},
	}
}
func (p *player) stream(w http.ResponseWriter, r *http.Request, t string) {
	p.mu.Lock()
	if p.ticket == "" || p.ticket != t || p.started {
		p.mu.Unlock()
		http.Error(w, "Stream unavailable", 410)
		return
	}
	p.started = true
	target, track, direct := p.target, p.track, p.direct
	ctx, cancel := context.WithCancel(r.Context())
	done := make(chan struct{})
	p.cancel = cancel
	p.done = done
	p.mu.Unlock()
	defer close(done)
	defer cancel()
	req, e := http.NewRequestWithContext(ctx, "GET", target, nil)
	if e != nil {
		http.Error(w, "Invalid stream", 400)
		return
	}
	req.Header.Set("User-Agent", "UT4B")
	req.Header.Set("Accept", "*/*")
	req.Header.Set("Connection", "close")
	cl := p.client
	if cl == nil {
		cl = receiverHTTP()
	}
	resp, e := cl.Do(req)
	if e != nil || resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if resp != nil {
			resp.Body.Close()
		}
		if ctx.Err() == nil {
			p.fail(t, "الرسيفر لم يفتح البث. جرّب إعادة التشغيل أو اختر قناة أخرى.")
		}
		http.Error(w, "Receiver unavailable", 502)
		return
	}
	defer resp.Body.Close()
	process := exec.CommandContext(ctx, p.exe, streamArgs(track, direct)...)
	hide(process)
	stdin, e1 := process.StdinPipe()
	out, e2 := process.StdoutPipe()
	stderr, e3 := process.StderrPipe()
	if e1 != nil || e2 != nil || e3 != nil || process.Start() != nil {
		p.fail(t, "تعذّر بدء مشغل الفيديو. تأكد من وجود مجلد media بجانب البرنامج.")
		http.Error(w, "Player unavailable", 500)
		return
	}
	go func() { defer stdin.Close(); io.CopyBuffer(stdin, resp.Body, make([]byte, 65536)) }()
	logsDone := make(chan struct{})
	go func() { defer close(logsDone); p.listenLog(stderr, t) }()
	w.Header().Set("Content-Type", "video/mp4")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Accept-Ranges", "none")
	f, _ := w.(http.Flusher)
	buf := make([]byte, 65536)
	size := 0
	for {
		n, er := out.Read(buf)
		if n > 0 {
			size += n
			http.NewResponseController(w).SetWriteDeadline(time.Now().Add(12 * time.Second))
			if _, ew := w.Write(buf[:n]); ew != nil {
				cancel()
				break
			}
			if f != nil {
				f.Flush()
			}
		}
		if er != nil {
			break
		}
	}
	if ctx.Err() == nil && size < 512 {
		p.fail(t, "لم يتمكن المشغل من قراءة الصوت أو الصورة. جرّب قناة مجانية أو أعد المحاولة.")
		http.Error(w, "No playable tracks", 502)
	}
	cancel()
	resp.Body.Close()
	<-logsDone
	process.Wait()
}
