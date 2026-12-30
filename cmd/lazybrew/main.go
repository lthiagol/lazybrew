package main

import (
	"flag"
	"fmt"
	"os"
	"os/signal"
	"runtime/debug"
	"syscall"

	tea "charm.land/bubbletea/v2"
	"lazybrew/internal/app"
	"lazybrew/internal/brew"
)

// version is set at link time with -ldflags "-X main.version=...". Left empty,
// it falls back to the module version in the build info, then to "dev".
var version = ""

// buildVersion is the module version the binary was built from. A build from a
// checkout records "(devel)", which is not a version, so it reads as "dev".
func buildVersion() string {
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return info.Main.Version
	}
	return "dev"
}

// runProgram runs p to its end. However it ends, brew commands still running
// are stopped (a write interrupted, a read killed), and none starts after that,
// so brew never runs on with nobody watching it. Bubble Tea ends on SIGINT and
// SIGTERM; a closed terminal (SIGHUP) ends it here, unless lazybrew was started
// to ignore that.
func runProgram(p *tea.Program) error {
	if !signal.Ignored(syscall.SIGHUP) {
		hangup := make(chan os.Signal, 1)
		signal.Notify(hangup, syscall.SIGHUP)
		defer signal.Stop(hangup)
		go func() {
			// Each one: a hangup before the program has started is not seen by it.
			for range hangup {
				p.Quit()
			}
		}()
	}
	defer brew.Supervise()()
	_, err := p.Run()
	return err
}

func main() {
	showVersion := flag.Bool("version", false, "Print version and exit")
	configPath := flag.String("config", "", "Path to config file")
	configSample := flag.Bool("config-sample", false, "Print a documented sample config and exit")
	configCreate := flag.Bool("config-create", false, "Write the sample config to the config path and exit; never overwrites")
	enableDebug := flag.Bool("debug", false, "Enable debug logging")
	flag.Parse()

	if version == "" {
		version = buildVersion()
	}

	if *showVersion {
		fmt.Printf("lazybrew %s\n", version)
		return
	}

	// The config flags exit before the app is built, so they never touch brew.
	if *configSample || *configCreate {
		os.Exit(runConfigFlags(*configSample, *configCreate, *configPath, os.Stdout, os.Stderr))
	}

	m, err := app.New(app.Options{
		ConfigPath: *configPath,
		Debug:      *enableDebug,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}

	p := tea.NewProgram(m)

	err = runProgram(p)
	// Close the debug log file, if --debug opened one, before the process ends.
	brew.ResetLogger()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}
