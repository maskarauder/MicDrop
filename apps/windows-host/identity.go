package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/maskarauder/MicDrop/internal/identity"
)

// Only an omitted flag selects the default profile. An empty shell variable
// must not redirect a command such as remote forget to that profile.
func stateDirectoryFlag(flags *flag.FlagSet, usage string) *string {
	var dir string
	flags.Func("state-dir", usage, func(value string) error {
		if !filepath.IsAbs(value) {
			return errors.New("--state-dir requires an absolute directory")
		}
		dir = value
		return nil
	})
	return &dir
}

func runIdentity(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || (args[0] != "init" && args[0] != "status") {
		fmt.Fprintf(stderr, "Usage: %s identity init|status [--state-dir <absolute directory>]\n", hostCommand())
		return 2
	}
	flags := flag.NewFlagSet("identity "+args[0], flag.ContinueOnError)
	flags.SetOutput(stderr)
	directory := stateDirectoryFlag(flags, "absolute identity directory (defaults to the current user's MicDrop identity)")
	if flags.Parse(args[1:]) != nil {
		return 2
	}
	if flags.NArg() != 0 {
		fmt.Fprintln(stderr, "identity accepts flags only after init or status")
		return 2
	}
	var err error
	useDefault := *directory == ""
	if useDefault {
		*directory, err = identity.DefaultDirectory()
	}
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	store, err := identity.NewStore(*directory)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	var value *identity.Identity
	var created bool
	if args[0] == "init" {
		value, created, err = store.Ensure()
	} else {
		value, err = store.Load()
	}
	if errors.Is(err, os.ErrNotExist) {
		if useDefault {
			fmt.Fprintf(stderr, "No host identity exists. Run %s identity init to create one.\n", hostCommand())
		} else {
			fmt.Fprintf(stderr, "No host identity exists. Run %s identity init with the same --state-dir.\n", hostCommand())
		}
		return 1
	}
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	if err = writeJSON(stdout, struct {
		identity.Info
		Created          bool `json:"created"`
		PairingAvailable bool `json:"pairing_available"`
	}{value.Info(), created, true}); err != nil {
		fmt.Fprintln(stderr, "Unable to write identity status")
		return 1
	}
	return 0
}
