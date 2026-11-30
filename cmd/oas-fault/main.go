//go:build faults

// Command oas-fault plays a dishonest host operator on the test bed. It is built only with -tags faults.
//
//	oas-fault forge-tick --dir <host folder> --swarm <handle>
//	    with the host stopped, log a clock tick signed with its key whose state root replay doesn't give
//	oas-fault relay-author --entries <bridge folder>/entries.jsonl --author <id> --to <swarm url>
//	    send every message an author has in one history (a bridge's copy of it) to a host serving another
package main

import (
	"bufio"
	"context"
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/earakely-scale/OpenAgentSwarm/internal/bridge"
	"github.com/earakely-scale/OpenAgentSwarm/internal/host"
	"github.com/earakely-scale/OpenAgentSwarm/internal/proto"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: oas-fault forge-tick|relay-author [flags]")
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "forge-tick":
		err = forgeTick(os.Args[2:])
	case "relay-author":
		err = relayAuthor(os.Args[2:])
	default:
		err = fmt.Errorf("unknown command %q", os.Args[1])
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "oas-fault:", err)
		os.Exit(1)
	}
}

func forgeTick(args []string) error {
	fs := flag.NewFlagSet("forge-tick", flag.ExitOnError)
	dir := fs.String("dir", "", "the stopped host's data folder")
	name := fs.String("name", "", "the host's name, as it runs with --name")
	handle := fs.String("swarm", "", "the swarm's handle")
	fs.Parse(args)
	raw, err := os.ReadFile(filepath.Join(*dir, "host.key"))
	if err != nil {
		return err
	}
	seed, err := hex.DecodeString(strings.TrimSpace(string(raw)))
	if err != nil || len(seed) != ed25519.SeedSize {
		return errors.New("host.key is not a hex seed")
	}
	key := ed25519.NewKeyFromSeed(seed)
	h, err := host.New(host.Config{Dir: *dir, Name: *name, Key: key, DisableTicks: true})
	if err != nil {
		return err
	}
	s := h.FaultSwarm(*handle)
	if s == nil {
		return fmt.Errorf("no swarm %q in %s", *handle, *dir)
	}
	index, err := s.ForgeTick(key)
	if err != nil {
		return err
	}
	fmt.Printf("forged a tick with a wrong state root at entry %d\n", index)
	return nil
}

func relayAuthor(args []string) error {
	fs := flag.NewFlagSet("relay-author", flag.ExitOnError)
	entries := fs.String("entries", "", "a bridge's entries.jsonl: its copy of one history")
	author := fs.String("author", "", "whose messages to send")
	to := fs.String("to", "", "the swarm URL of the host serving the other history")
	fs.Parse(args)
	f, err := os.Open(*entries)
	if err != nil {
		return err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 16<<20)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	sent := 0
	for sc.Scan() {
		var e host.Entry
		if json.Unmarshal(sc.Bytes(), &e) != nil {
			continue
		}
		var m proto.Message
		if json.Unmarshal(e.Message, &m) != nil {
			continue
		}
		meta, err := m.SwarmMeta()
		if err != nil || meta.Author != *author {
			continue
		}
		res, err := bridge.SendMessage(ctx, http.DefaultClient, strings.TrimSuffix(*to, "/"), m)
		if err != nil {
			fmt.Printf("entry %d: %v\n", e.Index, err)
			continue
		}
		fmt.Printf("entry %d relayed as %d\n", e.Index, res.Index)
		sent++
	}
	if sent == 0 {
		return fmt.Errorf("no message by %s was relayed", *author)
	}
	return sc.Err()
}
