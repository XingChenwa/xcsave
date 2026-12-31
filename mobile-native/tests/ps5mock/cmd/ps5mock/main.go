// ps5mock is an explicitly selected local test tool. It is not linked into
// either mobile application and never calls a production save service.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"time"

	mock "xcsave.fun/mobile-ps5mock"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
func run() error {
	mode := flag.String("mode", "download", "discover, pair, download, or receive")
	host := flag.String("host", "127.0.0.1", "local IPv4 to bind the synthetic PS5")
	peer := flag.String("peer", "127.0.0.1", "test client's IPv4 for pair/receive")
	control := flag.Int("control-port", 1004, "synthetic control port")
	data := flag.Int("data-port", 1005, "synthetic data port")
	discovery := flag.Int("discovery-port", 1006, "synthetic discovery port")
	fixture := flag.String("fixture", filepath.Join("..", "..", "engine", "testdata", "gta6-standard-editor-synthetic-workspace.zip"), "existing synthetic editor fixture only")
	stateFile := flag.String("state-file", "", "optional fixture endpoints JSON output")
	work := flag.String("work-dir", "", "optional private test metadata directory")
	duration := flag.Duration("timeout", 10*time.Minute, "maximum local test lifetime")
	flag.Parse()
	if net.ParseIP(*host) == nil || net.ParseIP(*host).To4() == nil || net.ParseIP(*peer) == nil || net.ParseIP(*peer).To4() == nil {
		return fmt.Errorf("test endpoints must be IPv4")
	}
	for _, port := range []int{*control, *data, *discovery} {
		if port < 1 || port > 65535 {
			return fmt.Errorf("test port is invalid")
		}
	}
	if filepath.Base(*fixture) != "gta6-standard-editor-synthetic-workspace.zip" && filepath.Base(*fixture) != "nioh3-save-editor-synthetic-workspace.zip" {
		return fmt.Errorf("refusing a nonsynthetic fixture filename")
	}
	directory := *work
	if directory == "" {
		var err error
		directory, err = os.MkdirTemp("", "xcsave-ps5mock-")
		if err != nil {
			return err
		}
	}
	f, err := mock.LoadFixture(*fixture, directory)
	if err != nil {
		return err
	}
	h, err := mock.NewHost(f)
	if err != nil {
		return err
	}
	h.IP = *host
	h.PeerIP = *peer
	h.ControlPort = *control
	h.DataPort = *data
	h.DiscoveryPort = *discovery
	state := map[string]any{"testOnly": true, "mode": *mode, "console": h.Console(), "peer": *peer, "fixture": "synthetic-only", "notes": "Requires the test native callback (FixedKeys and marked ZIP wrapper); never use a production provider or a real console."}
	encoded, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	if *stateFile != "" {
		if err = os.MkdirAll(filepath.Dir(*stateFile), 0700); err != nil {
			return err
		}
		if err = os.WriteFile(*stateFile, encoded, 0600); err != nil {
			return err
		}
	}
	fmt.Println(string(encoded))
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	ctx, timeoutCancel := context.WithTimeout(ctx, *duration)
	defer timeoutCancel()
	switch *mode {
	case "discover":
		stop, e := h.Advertise(ctx)
		if e != nil {
			return e
		}
		defer stop()
		<-ctx.Done()
		return nil
	case "pair":
		return h.Pair(ctx)
	case "download":
		done, e := h.StartDownload(ctx)
		if e != nil {
			return e
		}
		select {
		case e = <-done:
			return e
		case <-ctx.Done():
			return ctx.Err()
		}
	case "receive":
		return h.ReceiveReturn(ctx)
	default:
		return fmt.Errorf("unknown test mode")
	}
}
