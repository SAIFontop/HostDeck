//go:build !windows

package main

import "os/exec"

func launchBrowser(url string) {
	for _, c := range []string{"xdg-open", "open"} {
		if p, err := exec.LookPath(c); err == nil {
			_ = exec.Command(p, url).Start()
			return
		}
	}
}

func pauseIfOwnWindow() {}
