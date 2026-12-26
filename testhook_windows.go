//go:build wstest

package main

import (
	"net/url"
	"os"
)

// Only in test builds: tells the test driver where the app is listening.
func init() {
	if l := os.Getenv("WB_LINKS"); l != "" {
		linkURLs = []string{l}
		trusted = func(*url.URL) bool { return true }
	}
	onURL = func(u string) { os.WriteFile(os.Getenv("WS_URLFILE"), []byte(u), 0o600) }
}
