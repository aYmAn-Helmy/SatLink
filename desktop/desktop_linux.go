package main

import (
	"fmt"
	"os/exec"
)

func hide(c *exec.Cmd)          {}
func engine() string            { s, _ := exec.LookPath("ffmpeg"); return s }
func openWindow(u string) error { fmt.Println(u); return nil }
func message(s string)          { fmt.Println(s) }
