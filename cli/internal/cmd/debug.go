package cmd

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"agentcote/cli/internal/config"
	"agentcote/cli/internal/debuglog"
)

// RunDebug implements `cote debug [status|on|off|tail|clear] [--lines N] [--json]`.
func RunDebug(args []string, stdout, stderr io.Writer) int {
	printHelp := func(w io.Writer) {
		fmt.Fprintln(w, "Usage: cote debug [status|on|off|tail|clear] [flags]")
		fmt.Fprintln(w, "")
		fmt.Fprintln(w, "Inspect or toggle redacted local CLI debug logging (<StateDir>/debug.log).")
		fmt.Fprintln(w, "")
		fmt.Fprintln(w, "Subcommands:")
		fmt.Fprintln(w, "  status  Show debug mode status and log file path (supports --json)")
		fmt.Fprintln(w, "  on      Enable persistent CLI debug logging in config.json")
		fmt.Fprintln(w, "  off     Disable persistent CLI debug logging in config.json")
		fmt.Fprintln(w, "  tail    Print recent redacted debug log entries (supports --lines N)")
		fmt.Fprintln(w, "  clear   Delete the local debug.log file")
		fmt.Fprintln(w, "")
		fmt.Fprintln(w, "Examples:")
		fmt.Fprintln(w, "  cote debug status --json")
		fmt.Fprintln(w, "  cote debug on")
		fmt.Fprintln(w, "  cote debug tail --lines 50")
		fmt.Fprintln(w, "  cote debug clear")
	}

	if len(args) > 0 && (args[0] == "-h" || args[0] == "--help" || args[0] == "help") {
		printHelp(stdout)
		return 0
	}

	sub := "status"
	subArgs := args
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		sub = strings.ToLower(strings.TrimSpace(args[0]))
		subArgs = args[1:]
	}

	switch sub {
	case "status":
		fs := flag.NewFlagSet("debug status", flag.ContinueOnError)
		fs.SetOutput(stderr)
		jsonOut := fs.Bool("json", false, "output JSON")
		setUsage(fs,
			"cote debug status [--json]",
			"Show whether CLI debug logging is enabled and where logs are written.",
			"  cote debug status\n  cote debug status --json",
		)
		if done, code := parseFlags(fs, subArgs); done {
			return code
		}
		cfg, _ := config.Load()
		envEnabled := config.IsDebugEnabled(nil)
		cfgEnabled := cfg != nil && cfg.Debug
		enabled := envEnabled || cfgEnabled
		logPath := debuglog.LogPath()
		var sizeBytes int64
		if info, err := os.Stat(logPath); err == nil {
			sizeBytes = info.Size()
		}
		if *jsonOut {
			enc := json.NewEncoder(stdout)
			enc.SetIndent("", "  ")
			_ = enc.Encode(map[string]any{
				"enabled":        enabled,
				"config_enabled": cfgEnabled,
				"env_enabled":    envEnabled,
				"log_path":       logPath,
				"size_bytes":     sizeBytes,
			})
			return 0
		}
		state := "off"
		if enabled {
			state = "on"
		}
		source := "config"
		if envEnabled && !cfgEnabled {
			source = "COTE_DEBUG env"
		} else if envEnabled && cfgEnabled {
			source = "config + COTE_DEBUG env"
		}
		fmt.Fprintf(stdout, "Debug mode: %s (%s)\n", state, source)
		fmt.Fprintf(stdout, "Log path:   %s (%d bytes)\n", logPath, sizeBytes)
		return 0

	case "on", "off":
		fs := flag.NewFlagSet("debug "+sub, flag.ContinueOnError)
		fs.SetOutput(stderr)
		setUsage(fs,
			"cote debug "+sub,
			"Persistently toggle CLI debug logging in config.json.",
			"  cote debug on\n  cote debug off",
		)
		if done, code := parseFlags(fs, subArgs); done {
			return code
		}
		cfg, err := config.Load()
		if err != nil {
			fmt.Fprintf(stderr, "error: load config: %v\n", err)
			return 1
		}
		cfg.Debug = (sub == "on")
		if err := cfg.Save(); err != nil {
			fmt.Fprintf(stderr, "error: save config: %v\n", err)
			return 1
		}
		if cfg.Debug {
			debuglog.Logf("debug", "debug mode enabled via CLI")
			fmt.Fprintf(stdout, "✓ Debug mode enabled (log: %s)\n", debuglog.LogPath())
		} else {
			fmt.Fprintln(stdout, "✓ Debug mode disabled.")
		}
		return 0

	case "tail":
		fs := flag.NewFlagSet("debug tail", flag.ContinueOnError)
		fs.SetOutput(stderr)
		lines := fs.Int("lines", 50, "number of lines to print")
		setUsage(fs,
			"cote debug tail [--lines N]",
			"Print the last N redacted lines from debug.log.",
			"  cote debug tail\n  cote debug tail --lines 100",
		)
		if done, code := parseFlags(fs, subArgs); done {
			return code
		}
		out, err := debuglog.Tail(*lines)
		if err != nil {
			fmt.Fprintf(stderr, "error: read debug log: %v\n", err)
			return 1
		}
		if len(out) == 0 {
			fmt.Fprintf(stdout, "No debug log entries (%s).\n", debuglog.LogPath())
			return 0
		}
		for _, line := range out {
			fmt.Fprintln(stdout, line)
		}
		return 0

	case "clear":
		fs := flag.NewFlagSet("debug clear", flag.ContinueOnError)
		fs.SetOutput(stderr)
		setUsage(fs,
			"cote debug clear",
			"Delete the local debug.log file.",
			"  cote debug clear",
		)
		if done, code := parseFlags(fs, subArgs); done {
			return code
		}
		if err := debuglog.Clear(); err != nil {
			fmt.Fprintf(stderr, "error: clear debug log: %v\n", err)
			return 1
		}
		fmt.Fprintf(stdout, "✓ Cleared %s\n", debuglog.LogPath())
		return 0

	default:
		fmt.Fprintf(stderr, "unknown debug subcommand: %s\n", sub)
		printHelp(stderr)
		return 2
	}
}
