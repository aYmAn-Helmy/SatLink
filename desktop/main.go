package main

import (
	"io"
	"log"
	"net"
	"net/http"
	"os"
	ossignal "os/signal"
	"path/filepath"
	"time"
)

func main() {
	d, _ := os.UserConfigDir()
	if os.Getenv("LOCALAPPDATA") != "" {
		d = os.Getenv("LOCALAPPDATA")
	}
	d = filepath.Join(d, "SatLink-Desktop")
	a := newApp(d, engine())
	log.SetOutput(io.Discard)
	if f, e := os.OpenFile(filepath.Join(d, "session.log"), os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0600); e == nil {
		defer f.Close()
		log.SetOutput(f)
	}
	if a.deck.exe == "" {
		message("فك ضغط الملف بالكامل أولاً. يلزم وجود media\\ffmpeg.exe بجانب البرنامج.")
		return
	}
	ln, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		message("تعذّر تشغيل واجهة البرنامج المحلية.")
		return
	}
	defer ln.Close()
	prefix := "/" + randToken() + "/"
	host := ln.Addr().String()
	srv := http.Server{Handler: a.handler(host, prefix), ReadHeaderTimeout: 4 * time.Second, ReadTimeout: 12 * time.Second, IdleTimeout: 40 * time.Second, MaxHeaderBytes: 32768}
	go srv.Serve(ln)
	if e = openWindow("http://" + host + prefix); e != nil {
		message("تعذّر فتح نافذة البرنامج. تأكد من وجود Edge أو Chrome.")
		return
	}
	quit := make(chan os.Signal, 1)
	ossignal.Notify(quit, os.Interrupt)
	for !a.stopped.Load() {
		select {
		case <-quit:
			a.stopped.Store(true)
		case <-time.After(time.Second):
			if time.Now().Unix()-a.beat.Load() > 110 {
				a.stopped.Store(true)
			}
		}
	}
	srv.Close()
	good := make(chan struct{})
	go func() { a.mu.Lock(); defer a.mu.Unlock(); a.disconnect(); close(good) }()
	select {
	case <-good:
	case <-time.After(2 * time.Second):
	}
}
