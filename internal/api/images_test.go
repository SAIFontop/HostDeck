package api

import "testing"

func TestAllowedImageURL(t *testing.T) {
	ok := []string{
		"https://cdn.cloudflare.steamstatic.com/steam/apps/730/header.jpg",
		"https://assets.papermc.io/brand/papermc_logo.512.png",
	}
	bad := []string{
		"http://cdn.cloudflare.steamstatic.com/steam/apps/730/header.jpg", // not https
		"https://evil.example.com/x.png",
		"https://cdn.cloudflare.steamstatic.com.evil.com/x.png",
		"file:///etc/passwd",
		"https://127.0.0.1/x.png",
	}
	for _, u := range ok {
		if !allowedImageURL(u) {
			t.Errorf("want allowed: %s", u)
		}
	}
	for _, u := range bad {
		if allowedImageURL(u) {
			t.Errorf("want rejected: %s", u)
		}
	}
}
