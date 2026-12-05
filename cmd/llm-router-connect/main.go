package main

import (
	"context"
	"flag"
	"fmt"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/tekinaltun/llm-router/internal/connect"
)

var Version = "0.1.0-dev"

func main() {
	if len(os.Args) < 2 {
		usage()
		return
	}
	switch os.Args[1] {
	case "pair":
		pairCmd(os.Args[2:])
	case "serve":
		serveCmd(os.Args[2:])
	case "key":
		keyCmd(os.Args[2:])
	case "status":
		if err := connect.Status(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	case "stop":
		if err := connect.StopBridge(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Println("bridge stopped")
	case "forget":
		connect.DeleteState()
		fmt.Println("device pairing removed")
	case "version", "--version", "-v":
		fmt.Println(Version)
	case "help", "--help", "-h":
		usage()
	default:
		fmt.Fprintln(os.Stderr, "unknown command:", os.Args[1])
		usage()
		os.Exit(2)
	}
}

func usage() {
	fmt.Print(`llm-router-connect — local bridge for LLM Router

  pair    --server URL --invite CODE [--name NAME] [--pin SPKI]
  serve   [--listen 127.0.0.1:8790]
  key     [--person] [--json]     print client settings (local token)
  status                          connection and remaining budget
  stop                            stop the local bridge
  forget                          remove this device's pairing
  version

The person key is stored in the OS keyring when available, otherwise in a
0600 file. It is never written into a client configuration file.
`)
}

func pairCmd(args []string) {
	fs := flag.NewFlagSet("pair", flag.ExitOnError)
	server := fs.String("server", "", "router API base, e.g. http://192.168.1.10:8787/v1")
	invite := fs.String("invite", "", "one-time invite code")
	link := fs.String("link", "", "llmrouter://pair?... invite link")
	name := fs.String("name", hostname(), "device name shown to the owner")
	pin := fs.String("pin", "", "server certificate SPKI SHA-256 (base64)")
	_ = fs.Parse(args)
	if *link != "" {
		if u, err := url.Parse(*link); err == nil {
			if *server == "" {
				*server = u.Query().Get("server")
			}
			if *invite == "" {
				*invite = u.Query().Get("invite")
			}
		}
	}
	if *server == "" || *invite == "" {
		fmt.Fprintln(os.Stderr, "pair requires --server and --invite (or --link)")
		os.Exit(2)
	}
	st, err := connect.Pair(connect.PairOptions{Server: *server, Invite: *invite,
		DeviceName: *name, PinSPKI: *pin, OnStatus: func(s string) { fmt.Fprintln(os.Stderr, s) }})
	if err != nil {
		fmt.Fprintln(os.Stderr, "pairing failed:", err)
		os.Exit(1)
	}
	fmt.Println("paired with", st.Server)
	if strings.HasPrefix(st.Server, "https://") && st.PinSPKI == "" {
		fmt.Println("warning: no certificate pin was recorded")
	}
	if strings.HasPrefix(st.Server, "http://") {
		fmt.Println("warning: this server URL is plain HTTP; enable TLS on the router for an encrypted channel")
	}
	fmt.Println("next: llm-router-connect serve")
	fmt.Println("then: llm-router-connect key")
}

func serveCmd(args []string) {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	listen := fs.String("listen", "127.0.0.1:8790", "loopback listen address")
	_ = fs.Parse(args)
	b, err := connect.NewBridge(*listen)
	if err != nil {
		fmt.Fprintln(os.Stderr, "cannot start bridge:", err)
		os.Exit(1)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := b.Serve(ctx); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func keyCmd(args []string) {
	fs := flag.NewFlagSet("key", flag.ExitOnError)
	person := fs.Bool("person", false, "also print the person key (sensitive)")
	jsonOut := fs.Bool("json", false, "JSON output")
	_ = fs.Parse(args)
	if err := connect.PrintKey(*person, *jsonOut); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func hostname() string {
	h, err := os.Hostname()
	if err != nil || h == "" {
		return "llm-router-device"
	}
	return h
}
