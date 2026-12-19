package main

import (
	"bytes"
	"flag"
	"fmt"
	"net/http"
	"os"
	"time"

	"github.com/birthdates/hooklab/internal/server"
	"github.com/birthdates/hooklab/internal/sig"
	"github.com/birthdates/hooklab/internal/store"
)

var version = "v0.1.0"

func main() {
	if len(os.Args) < 2 {
		runServe(nil)
		return
	}
	switch os.Args[1] {
	case "serve":
		runServe(os.Args[2:])
	case "send":
		runSend(os.Args[2:])
	case "version":
		fmt.Printf("hooklab %s\n", version)
	case "help", "-h", "--help":
		printUsage()
	default:
		fmt.Fprintf(os.Stderr, "Unknown command: %s\n", os.Args[1])
		printUsage()
		os.Exit(1)
	}
}

func runServe(args []string) {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	port := fs.Int("port", 8787, "HTTP port to listen on")
	host := fs.String("host", "127.0.0.1", "Host interface to bind")
	dataPath := fs.String("data", "hooklab-data.json", "Path to persistent JSON store")
	_ = fs.Parse(args)

	st, err := store.Open(*dataPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error opening store: %v\n", err)
		os.Exit(1)
	}
	srv := server.New(st, version)
	addr := fmt.Sprintf("%s:%d", *host, *port)
	fmt.Printf("HookLab %s listening on http://%s\n", version, addr)
	fmt.Printf("  UI:     http://%s/\n", addr)
	fmt.Printf("  Ingest: http://%s/in/<endpoint>\n", addr)
	if err := http.ListenAndServe(addr, srv); err != nil {
		fmt.Fprintf(os.Stderr, "Server error: %v\n", err)
		os.Exit(1)
	}
}

func runSend(args []string) {
	fs := flag.NewFlagSet("send", flag.ExitOnError)
	url := fs.String("url", "http://127.0.0.1:8787/in/github-push", "Target webhook URL")
	body := fs.String("body", `{"event":"ping","source":"hooklab-cli"}`, "JSON payload body")
	secret := fs.String("secret", "", "Optional HMAC-SHA256 secret (sets X-Hub-Signature-256)")
	_ = fs.Parse(args)

	payload := []byte(*body)
	req, err := http.NewRequest(http.MethodPost, *url, bytes.NewReader(payload))
	if err != nil {
		fmt.Fprintf(os.Stderr, "Invalid URL: %v\n", err)
		os.Exit(1)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "HookLab-CLI/"+version)
	if *secret != "" {
		req.Header.Set("X-Hub-Signature-256", "sha256="+sig.Sign(payload, *secret, "sha256"))
	}
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Request failed: %v\n", err)
		os.Exit(1)
	}
	defer resp.Body.Close()
	fmt.Printf("Sent webhook to %s -> HTTP %d\n", *url, resp.StatusCode)
}

func printUsage() {
	fmt.Println(`HookLab — Local Webhook Inspector & Replay Studio

Usage:
  hooklab serve [--port 8787] [--host 127.0.0.1] [--data hooklab-data.json]
  hooklab send  [--url http://127.0.0.1:8787/in/github-push] [--body '{}'] [--secret whsec_...]
  hooklab version`)
}
