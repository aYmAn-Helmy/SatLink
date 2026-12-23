package main

import (
	"bytes"
	"compress/zlib"
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const ctrlPort = "20000"
const maxReply = 16 << 20

var errOffline = errors.New("تعذّر الاتصال بالرسيفر. تأكد من عنوانه واتصاله بنفس الراوتر، وأغلق تطبيق الموبايل مؤقتًا.")
var errNoReply = errors.New("لم يردّ الرسيفر في الوقت المحدد.")
var errInvalid = errors.New("لم يصل رد متوافق من الرسيفر.")
var sidPattern = regexp.MustCompile("^[0-9]{4,20}$")
var fourteen = regexp.MustCompile(`(?:^|[^0-9])([0-9]{14})(?:[^0-9]|$)`)
var startPattern = regexp.MustCompile(`Start([0-9]{7})End`)

func identity() string {
	var b [22]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	b[6] = b[6]&15 | 64
	b[8] = b[8]&63 | 128
	return fmt.Sprintf("%x-%x-%x-%x-%x-%02x:%02x:%02x:%02x:%02x:%02x", b[:4], b[4:6], b[6:8], b[8:10], b[10:16], b[16], b[17], b[18], b[19], b[20], b[21])
}
func hello(uid string) string {
	return `<?xml version='1.0' encoding='UTF-8' standalone='yes' ?><Command request="998"><data>TV Live</data><uuid>` + uid + `</uuid></Command>`
}
func frame(payload string) []byte {
	return []byte(fmt.Sprintf("Start%07dEnd%s", len(payload), payload))
}
func request(code int) string { return fmt.Sprintf(`{"request":"%d"}`, code) }
func pageRequest(pos int) string {
	return fmt.Sprintf(`{"FromIndex":"%d","ToIndex":"%d","request":"0"}`, pos, pos+99)
}
func selectRequest(id string) string {
	return `{"request":"1000","array":[{"TvState":"0","ProgramId":"` + id + `"}]}`
}
func playRequest(id string) string {
	return `{"request":"1009","array":[{"TvState":"0","ProgramId":"` + id + `","iResolutionRatio":"1","iBitrate":"0"}]}`
}
func epgRequest(id string) string { return `{"request":"5","array":[{"ProgramId":"` + id + `"}]}` }
func privateIP(s string) bool {
	a, e := netip.ParseAddr(s)
	return e == nil && a.Is4() && a.IsPrivate() && !a.IsLoopback()
}
func bestText(p []byte) string {
	p = bytes.TrimLeft(p, "\x00 \r\n\t")
	if len(p) > 1 && p[0] == 0x78 {
		zr, e := zlib.NewReader(bytes.NewReader(p))
		if e == nil {
			raw, err := io.ReadAll(io.LimitReader(zr, maxReply+1))
			zr.Close()
			if len(raw) > maxReply {
				return ""
			}
			if len(raw) > 0 && (err == nil || err == io.ErrUnexpectedEOF) {
				p = raw
			}
		}
	}
	if utf8.Valid(p) {
		return strings.Trim(string(p), "\ufeff\x00 \n\t\r")
	}
	// Receivers with older Arabic channel lists may return one of these encodings.
	best := ""
	score := -1 << 30
	for _, table := range [][]rune{cp1256, iso6} {
		var b strings.Builder
		v := 0
		for _, c := range p {
			r := rune(c)
			if c >= 128 {
				r = table[c-128]
				if r >= 0x621 && r <= 0x64a {
					v += 2
				} else if r == '�' || r < 0xa0 {
					v -= 5
				} else if r >= 0xc0 && r <= 0xff {
					v--
				}
			}
			b.WriteRune(r)
		}
		if v > score {
			best = b.String()
			score = v
		}
	}
	return strings.Trim(best, "\x00 \n\t\r")
}

// A response may contain notifications followed by the requested GCDH frame.
// Read only complete frames, including those wrapped by a Start...End header.
func unpack(b []byte, want int) (out []byte, match bool, complete bool) {
	var last []byte
	for len(b) > 0 {
		if len(b) >= 15 && bytes.HasPrefix(b, []byte("Start")) && string(b[12:15]) == "End" {
			n, e := strconv.Atoi(string(b[5:12]))
			if e != nil || n < 0 || n > maxReply {
				return last, false, false
			}
			if len(b) < 15+n {
				return last, false, false
			}
			inner := b[15 : 15+n]
			b = b[15+n:]
			if bytes.HasPrefix(inner, []byte("GCDH")) {
				x, ok, done := unpack(inner, want)
				if ok {
					return x, true, done
				}
				if done {
					last = x
				}
				continue
			}
			return inner, true, true
		}
		if len(b) < 16 || string(b[:4]) != "GCDH" {
			return last, false, false
		}
		n := int(binary.LittleEndian.Uint32(b[4:8]))
		code := int(binary.LittleEndian.Uint32(b[8:12]))
		if n > maxReply || len(b) < 16+n {
			return last, false, false
		}
		body := b[16 : 16+n]
		if len(body) > 0 {
			last = body
		}
		if code == want || want < 0 {
			return body, true, true
		}
		b = b[16+n:]
	}
	return last, false, true
}
func readResponse(conn net.Conn, code int, limit time.Duration) (string, error) {
	deadline := time.Now().Add(limit)
	raw := make([]byte, 0, 65536)
	var buf [16384]byte
	var idle time.Time
	for len(raw) < maxReply {
		until := deadline
		if !idle.IsZero() && idle.Before(until) {
			until = idle
		}
		conn.SetReadDeadline(until)
		n, e := conn.Read(buf[:])
		if n > 0 {
			raw = append(raw, buf[:n]...)
			if len(raw) >= 15 {
				body, ok, done := unpack(raw, code)
				if ok {
					return bestText(body), nil
				}
				if done || (!bytes.HasPrefix(raw, []byte("GCDH")) && !bytes.HasPrefix(raw, []byte("Start"))) {
					gap := 170 * time.Millisecond
					if code == 0 || code == 22 || code == 24 {
						gap = 350 * time.Millisecond
					}
					if done && code != 0 {
						gap = 540 * time.Millisecond
					}
					idle = time.Now().Add(gap)
				} else {
					idle = time.Time{}
				}
			} else if !bytes.HasPrefix([]byte("GCDH"), raw) && !bytes.HasPrefix([]byte("Start"), raw) {
				idle = time.Now().Add(280 * time.Millisecond)
			}
		}
		if e != nil || time.Now().After(deadline) {
			if len(raw) == 0 {
				if e != nil && !errors.Is(e, io.EOF) {
					if ne, ok := e.(net.Error); ok && ne.Timeout() {
						return "", errNoReply
					}
					return "", errOffline
				}
				return "", io.EOF
			}
			break
		}
	}
	if len(raw) >= maxReply {
		return "", errInvalid
	}
	if m := startPattern.FindIndex(raw); m != nil && m[0] > 0 && m[0] < 80 {
		raw = raw[m[0]:]
	}
	if b, ok, done := unpack(raw, code); ok || done {
		return bestText(b), nil
	}
	if bytes.HasPrefix(raw, []byte("GCDH")) || bytes.HasPrefix(raw, []byte("Start")) {
		return "", errInvalid
	}
	return bestText(raw), nil
}

type receiver struct {
	mu      sync.Mutex
	ip, uid string
	conn    net.Conn
	dial    func(context.Context, string, time.Duration) (net.Conn, error)
}

func dialReceiver(ctx context.Context, ip string, timeout time.Duration) (net.Conn, error) {
	d := net.Dialer{Timeout: timeout, KeepAlive: 15 * time.Second}
	return d.DialContext(ctx, "tcp4", net.JoinHostPort(ip, ctrlPort))
}
func (r *receiver) closeLocked() {
	if r.conn != nil {
		r.conn.Close()
		r.conn = nil
	}
}
func (r *receiver) close() { r.mu.Lock(); defer r.mu.Unlock(); r.closeLocked() }
func (r *receiver) open(ctx context.Context) error {
	if r.conn != nil {
		return nil
	}
	dial := r.dial
	if dial == nil {
		dial = dialReceiver
	}
	c, e := dial(ctx, r.ip, 4*time.Second)
	if e != nil {
		return errOffline
	}
	r.conn = c
	if tc, ok := c.(*net.TCPConn); ok {
		tc.SetNoDelay(true)
	}
	c.SetWriteDeadline(time.Now().Add(2 * time.Second))
	if _, e = c.Write(frame(hello(r.uid))); e != nil {
		r.closeLocked()
		return errOffline
	}
	select {
	case <-ctx.Done():
		r.closeLocked()
		return ctx.Err()
	case <-time.After(1000 * time.Millisecond):
	}
	_, e = readResponse(c, 998, 1250*time.Millisecond)
	if e != nil && e != errNoReply {
		r.closeLocked()
		return errOffline
	}
	return nil
}
func (r *receiver) ask(ctx context.Context, code int, body string) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if body == "" {
		body = request(code)
	}
	for attempt := 0; attempt < 2; attempt++ {
		if e := r.open(ctx); e != nil {
			return "", e
		}
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		c := r.conn
		// Drain unsolicited status left in the socket before a new request.
		c.SetReadDeadline(time.Now().Add(time.Millisecond))
		var stale [4096]byte
		for i := 0; i < 16; i++ {
			if _, err := c.Read(stale[:]); err != nil {
				break
			}
		}
		c.SetWriteDeadline(time.Now().Add(2 * time.Second))
		_, err := c.Write(frame(body))
		timeout := 2400 * time.Millisecond
		switch code {
		case 0, 22, 24:
			timeout = 4500 * time.Millisecond
		case 1012:
			timeout = 700 * time.Millisecond
		case 403, 5, 26:
			timeout = 1400 * time.Millisecond
		case 1009:
			timeout = 4200 * time.Millisecond
		}
		var ans string
		if err == nil {
			ans, err = readResponse(c, code, timeout)
		}
		if err == nil {
			return ans, nil
		}
		if err == errNoReply && code != 0 && code != 3 && code != 1009 {
			return "", errNoReply
		}
		r.closeLocked()
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if attempt > 0 || code == 1000 || code == 401 || code == 405 || code == 402 || code == 1012 || code == 5 || code == 403 {
			if err == errNoReply || err == errInvalid {
				return "", err
			}
			return "", errOffline
		}
	}
	return "", errNoReply
}
func (r *receiver) current(ctx context.Context) (string, error) {
	ans, e := r.ask(ctx, 3, "")
	if e != nil {
		return "", e
	}
	return currentID(ans), nil
}
func currentID(answer string) string {
	for _, o := range objects(answer) {
		id := pick(o, "CurProgramId", "CurrentServiceID", "CurServiceID", "ProgramId", "ServiceID", "CurProgram", "sid")
		if sidPattern.MatchString(id) {
			return id
		}
	}
	if m := fourteen.FindStringSubmatch(answer); len(m) > 1 {
		return m[1]
	}
	return ""
}

var absoluteStream = regexp.MustCompile(`(?i)https?://[^\s"'<>{}\]\\]+`)
var simpleStream = regexp.MustCompile(`(?i)(?:\d{1,3}(?:\.\d{1,3}){3}:\d{2,5})?/player\.\d+(?:\?[^\s"'<>{}\]\\]*)?`)

func extractStream(s string) string {
	s = strings.ReplaceAll(strings.ReplaceAll(s, `\/`, "/"), "&amp;", "&")
	if v := absoluteStream.FindString(s); v != "" {
		return v
	}
	if v := simpleStream.FindString(s); v != "" {
		if v[0] != '/' {
			return "http://" + v
		}
		return v
	}
	for _, o := range objects(s) {
		if v := pick(o, "streamurl", "url", "playurl"); v != "" {
			return v
		}
	}
	return ""
}
func resolveStream(raw, ip string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > 4096 {
		return "", errInvalid
	}
	if !strings.Contains(raw, "://") {
		raw = "http://" + ip + ":8085/" + strings.TrimLeft(raw, "/")
	}
	u, e := url.Parse(raw)
	if e != nil || u.User != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return "", errInvalid
	}
	port := u.Port()
	if port == "" {
		if u.Scheme == "https" {
			port = "443"
		} else {
			port = "8085"
		}
	}
	n, err := strconv.Atoi(port)
	if err != nil || n <= 0 || n > 65535 || n == 20000 {
		return "", errInvalid
	}
	u.Host = net.JoinHostPort(ip, port)
	u.Fragment = ""
	return u.String(), nil
}
