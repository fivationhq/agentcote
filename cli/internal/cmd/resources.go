package cmd

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"agentcote/cli/internal/config"
	"agentcote/cli/internal/coteclient"
	"agentcote/cli/internal/projectkey"
	"agentcote/cli/internal/rules"
	"agentcote/cli/internal/secrets"
)

// Overrideable in unit tests so probes never depend on host services.
var (
	ollamaBaseURL   = "http://127.0.0.1:11434"
	lmStudioBaseURL = "http://127.0.0.1:1234"
)

// ProbeLocalResources gathers strictly non-secret hardware, local LLM model names,
// cloud/dev CLI availability (PATH only), and boolean API env-var presence (never values!).
func ProbeLocalResources() coteclient.ResourceReportPayload {
	hw := &coteclient.HardwareInfo{
		OS:     runtime.GOOS,
		Arch:   runtime.GOARCH,
		CPUs:   runtime.NumCPU(),
		RAMGB:  probeRAMGB(),
		GPUs:   probeGPUs(),
		Source: "probe",
	}

	var models []coteclient.LocalModelInfo
	models = append(models, coteclient.ProbeOllamaModels(ollamaBaseURL)...)
	models = append(models, coteclient.ProbeLMStudioModels(lmStudioBaseURL)...)

	cliCandidates := []struct {
		name     string
		bins     []string
		category string
	}{
		{"Google Colab CLI", []string{"colab", "google-colab"}, "cloud"},
		{"RunPod", []string{"runpodctl"}, "cloud"},
		{"Hugging Face", []string{"hf", "huggingface-cli"}, "cloud"},
		{"Kaggle", []string{"kaggle"}, "cloud"},
		{"Docker", []string{"docker"}, "compute"},
		{"Fly.io", []string{"fly", "flyctl"}, "cloud"},
		{"GitHub CLI", []string{"gh"}, "dev"},
		{"Cloudflare Wrangler", []string{"wrangler"}, "cloud"},
		{"Google Cloud", []string{"gcloud"}, "cloud"},
		{"AWS CLI", []string{"aws"}, "cloud"},
	}
	var tools []coteclient.CloudToolInfo
	for _, cand := range cliCandidates {
		found := false
		for _, bin := range cand.bins {
			if _, err := exec.LookPath(bin); err == nil {
				found = true
				break
			}
		}
		if found {
			tools = append(tools, coteclient.CloudToolInfo{
				Name:      cand.name,
				Available: true,
				Category:  cand.category,
			})
		}
	}

	// Strictly boolean presence check — NEVER reads, logs, or transmits env var values!
	apiEnvCandidates := []struct {
		provider string
		envVars  []string
	}{
		{"Anthropic API", []string{"ANTHROPIC_API_KEY"}},
		{"OpenAI API", []string{"OPENAI_API_KEY"}},
		{"OpenRouter", []string{"OPENROUTER_API_KEY"}},
		{"Ollama Cloud", []string{"OLLAMA_API_KEY"}},
		{"Google AI Studio", []string{"GEMINI_API_KEY", "GOOGLE_API_KEY"}},
		{"Hugging Face", []string{"HF_TOKEN", "HUGGING_FACE_HUB_TOKEN"}},
		{"RunPod", []string{"RUNPOD_API_KEY"}},
		{"Kaggle", []string{"KAGGLE_KEY", "KAGGLE_API_TOKEN"}},
		{"GitHub", []string{"GITHUB_TOKEN", "GH_TOKEN"}},
	}
	var apis []coteclient.APIAccessInfo
	for _, cand := range apiEnvCandidates {
		for _, envName := range cand.envVars {
			if strings.TrimSpace(os.Getenv(envName)) != "" {
				apis = append(apis, coteclient.APIAccessInfo{
					Provider:   cand.provider,
					Configured: true,
					EnvVar:     envName,
				})
				break
			}
		}
	}

	return coteclient.ResourceReportPayload{
		Hardware:    hw,
		LocalModels: models,
		CloudTools:  tools,
		APIAccess:   apis,
	}
}

func probeRAMGB() int {
	if runtime.GOOS == "darwin" {
		out, err := exec.Command("sysctl", "-n", "hw.memsize").Output()
		if err == nil {
			if b, err := strconv.ParseUint(strings.TrimSpace(string(out)), 10, 64); err == nil && b > 0 {
				return int((b + (1<<30 - 1)) / (1 << 30))
			}
		}
	} else if runtime.GOOS == "linux" {
		if data, err := os.ReadFile("/proc/meminfo"); err == nil {
			for _, line := range strings.Split(string(data), "\n") {
				if strings.HasPrefix(line, "MemTotal:") {
					fields := strings.Fields(line)
					if len(fields) >= 2 {
						if kb, err := strconv.ParseUint(fields[1], 10, 64); err == nil && kb > 0 {
							return int((kb + (1<<20 - 1)) / (1 << 20))
						}
					}
				}
			}
		}
	}
	return 0
}

func probeGPUs() []coteclient.GPUInfo {
	var gpus []coteclient.GPUInfo
	if _, err := exec.LookPath("nvidia-smi"); err == nil {
		out, err := exec.Command("nvidia-smi", "--query-gpu=name,memory.total,utilization.gpu", "--format=csv,noheader,nounits").Output()
		if err == nil {
			for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
				parts := strings.Split(line, ",")
				if len(parts) < 2 {
					continue
				}
				name := strings.TrimSpace(parts[0])
				if name == "" {
					continue
				}
				vramMB, _ := strconv.Atoi(strings.TrimSpace(parts[1]))
				g := coteclient.GPUInfo{Name: name, VRAMGB: (vramMB + 512) / 1024}
				if len(parts) >= 3 {
					if u, err := strconv.Atoi(strings.TrimSpace(parts[2])); err == nil {
						g.UtilPct = &u
					}
				}
				gpus = append(gpus, g)
			}
		}
	}
	if len(gpus) == 0 && runtime.GOOS == "darwin" && runtime.GOARCH == "arm64" {
		out, err := exec.Command("sysctl", "-n", "machdep.cpu.brand_string").Output()
		if err == nil {
			brand := strings.TrimSpace(string(out))
			if brand != "" {
				gpus = append(gpus, coteclient.GPUInfo{Name: brand + " (Unified)", VRAMGB: probeRAMGB()})
			}
		}
	}
	return gpus
}

func resolveNodeClientForResources(profileFlag, harnessFlag, workspaceFlag string) (*coteclient.Client, string, error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, "", fmt.Errorf("load config: %w", err)
	}
	profile, err := cfg.Active(profileFlag)
	if err != nil {
		return nil, "", err
	}
	ws := strings.TrimSpace(workspaceFlag)
	if ws == "" {
		if cwd, err := os.Getwd(); err == nil {
			if ruleList, err := rules.LoadDefault(); err == nil {
				if matched, st, _ := rules.ResolveMatch(ruleList, projectkey.ResolveDir(cwd), projectkey.Remote(cwd)); st == rules.StatusMatched {
					ws = matched
				}
			}
		}
	}
	if ws == "" {
		for _, n := range profile.Nodes {
			ws = n.WorkspaceName
			break
		}
	}
	if ws == "" {
		return nil, "", fmt.Errorf("no enrolled workspace found; pass --workspace")
	}
	h := resolveHarness(profile, harnessFlag, ws)
	nodeRef, ok := profile.FindNode(h, ws)
	if !ok && strings.TrimSpace(harnessFlag) == "" {
		// Several harnesses but no claude-code node here: any node of this machine will do.
		keys := make([]string, 0, len(profile.Nodes))
		for k := range profile.Nodes {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			if strings.EqualFold(profile.Nodes[k].WorkspaceName, ws) {
				h = strings.SplitN(k, "/", 2)[0]
				nodeRef, ok = profile.FindNode(h, ws)
				break
			}
		}
	}
	if !ok {
		return nil, "", fmt.Errorf("no enrolled node for harness %q in workspace %q", h, ws)
	}
	pw, err := secrets.Load(h + "/" + nodeRef.NodeID)
	if err != nil {
		return nil, "", fmt.Errorf("load node credential: %w", err)
	}
	client := newCoteClient(profile.HubURL, 5*time.Second, profile.ModeCap).WithSigningPolicy(profile.SigningPolicy())
	tok, err := client.AuthNodeFor(nodeRef.NodeID, nodeRef.Identity, pw)
	if err != nil {
		return nil, "", fmt.Errorf("authenticate node: %w", err)
	}
	return client, tok, nil
}

// machinePolicyFor describes this machine's own limits. Stage 1: remote changes always need
// confirmation and nothing is auto-allowed.
// pushMachinePolicy reports this machine's collaboration ceiling and signing rule right after a
// local change, so the hub's Security page does not wait for the next resource scan. Best effort.
func pushMachinePolicy(profileName string, stderr io.Writer) {
	done := make(chan error, 1)
	go func() {
		client, tok, err := resolveNodeClientForResources(profileName, "", "")
		if err == nil {
			err = client.ReportResources(tok, coteclient.ResourceReportPayload{MachinePolicy: machinePolicyFor(profileName)})
		}
		done <- err
	}()
	var err error
	select {
	case err = <-done:
	case <-time.After(2 * time.Second): // best effort: never hold up the local change
		err = errors.New("hub did not answer in time")
	}
	if err != nil {
		fmt.Fprintf(stderr, "Note: the hub shows this change after the next `cote resources scan --push` (%v).\n", err)
	}
}

func machinePolicyFor(profileFlag string) *coteclient.MachinePolicy {
	mp := &coteclient.MachinePolicy{CollabCeiling: config.CollabOff, RemoteCollabChange: "confirm", AutoAllowed: []string{}}
	if cfg, err := config.Load(); err == nil {
		if p, err := cfg.Active(profileFlag); err == nil {
			if p.CollabCap != "" {
				mp.CollabCeiling = p.CollabCap
			}
			mp.RequireSigned = p.RequireSignedControl
		}
	}
	return mp
}

func parseResetTimestamp(raw string, now time.Time) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", nil
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t.UTC().Format(time.RFC3339), nil
	}
	// Weekly limits are common, so allow a leading day count: 2d, 7d, 1d12h.
	days := 0
	if i := strings.Index(s, "d"); i > 0 {
		n, err := strconv.Atoi(s[:i])
		if err != nil || n < 0 || n > 366 {
			return "", fmt.Errorf("invalid --resets value %q (use RFC3339 or a duration like 3h30m, 2d, 1d12h)", raw)
		}
		days, s = n, s[i+1:]
	}
	d := time.Duration(days) * 24 * time.Hour
	if s != "" {
		rest, err := time.ParseDuration(s)
		if err != nil || rest < 0 {
			return "", fmt.Errorf("invalid --resets value %q (use RFC3339 or a duration like 3h30m, 2d, 1d12h)", raw)
		}
		d += rest
	}
	if d > 0 {
		return now.UTC().Add(d).Format(time.RFC3339), nil
	}
	return "", fmt.Errorf("invalid --resets value %q (use RFC3339 or a duration like 3h30m, 2d, 1d12h)", raw)
}

// RunResources implements `cote resources <scan|add|quota> ...` (Beta).
func RunResources(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		fmt.Fprintln(stdout, "Usage: cote resources <scan|add|quota> [flags]")
		fmt.Fprintln(stdout, "")
		fmt.Fprintln(stdout, "Report non-secret local/cloud resources, credits, and subscription quotas to your hub (Beta).")
		fmt.Fprintln(stdout, "Never pass API keys, tokens, or secrets; AgentCote checks env-var presence only.")
		fmt.Fprintln(stdout, "quota for Claude Code or Codex also reads the local account id and sends only its hash,")
		fmt.Fprintln(stdout, "so machines on one account share a row (a Codex Team workspace shares one row for all seats).")
		fmt.Fprintln(stdout, "")
		fmt.Fprintln(stdout, "Subcommands:")
		fmt.Fprintln(stdout, "  scan    Probe local hardware, Ollama/LM Studio models, cloud CLIs, and API presence")
		fmt.Fprintln(stdout, "  add     Report a session-memory resource or credit balance (e.g. Google Colab, Kaggle, RunPod)")
		fmt.Fprintln(stdout, "  quota   Report harness subscription usage and next reset time (Claude Code, Antigravity, Codex)")
		if len(args) == 0 {
			return 2
		}
		return 0
	}

	sub := args[0]
	subArgs := args[1:]

	switch sub {
	case "scan":
		fs := flag.NewFlagSet("resources scan", flag.ContinueOnError)
		fs.SetOutput(stderr)
		pushFlag := fs.Bool("push", false, "upload probed non-secret resources to the hub")
		shareFlag := fs.Bool("share-with-peers", false, "allow opted-in peers in the same workspace to see hardware/models/tools")
		everyFlag := fs.String("every", "", "repeat scan+push periodically (e.g. 60m, 1h)")
		workspaceFlag := fs.String("workspace", "", "workspace name")
		harnessFlag := fs.String("harness", "", "harness name")
		profileFlag := fs.String("profile", "", "profile name")
		jsonOut := fs.Bool("json", false, "output JSON")
		if done, code := parseFlags(fs, subArgs); done {
			return code
		}

		runOnce := func() int {
			report := ProbeLocalResources()
			if *shareFlag {
				t := true
				report.ShareWithPeers = &t
			}
			if *pushFlag {
				client, tok, err := resolveNodeClientForResources(*profileFlag, *harnessFlag, *workspaceFlag)
				if err != nil {
					fmt.Fprintf(stderr, "error: %v\n", err)
					return 1
				}
				report.MachinePolicy = machinePolicyFor(*profileFlag)
				if err := client.ReportResources(tok, report); err != nil {
					fmt.Fprintf(stderr, "error: %v\n", err)
					return 1
				}
			}
			if *jsonOut {
				_ = json.NewEncoder(stdout).Encode(report)
				return 0
			}
			fmt.Fprintf(stdout, "Hardware: %s/%s · %d CPUs · %d GB RAM · %d GPU(s)\n",
				report.Hardware.OS, report.Hardware.Arch, report.Hardware.CPUs, report.Hardware.RAMGB, len(report.Hardware.GPUs))
			for _, g := range report.Hardware.GPUs {
				fmt.Fprintf(stdout, "  GPU: %s (%d GB)\n", g.Name, g.VRAMGB)
			}
			var local, hosted []coteclient.LocalModelInfo
			for _, m := range report.LocalModels {
				if m.Hosted {
					hosted = append(hosted, m)
				} else {
					local = append(local, m)
				}
			}
			printModels := func(title string, models []coteclient.LocalModelInfo) {
				fmt.Fprintf(stdout, "%s: %d\n", title, len(models))
				for _, m := range models {
					loaded := ""
					if m.Loaded {
						loaded = " [in use]"
					}
					fmt.Fprintf(stdout, "  - %s: %s%s\n", m.Runtime, m.Name, loaded)
				}
			}
			printModels("Local LLM models", local)
			if len(hosted) > 0 {
				printModels("Hosted models (run in the cloud)", hosted)
			}
			fmt.Fprintf(stdout, "Cloud/dev CLIs: %d · APIs configured (presence only): %d\n", len(report.CloudTools), len(report.APIAccess))
			if *pushFlag {
				fmt.Fprintln(stdout, "✓ Pushed resource snapshot to hub.")
			} else {
				fmt.Fprintln(stdout, "(Preview only — pass --push to report to the hub.)")
			}
			return 0
		}

		if strings.TrimSpace(*everyFlag) == "" {
			return runOnce()
		}
		interval, err := time.ParseDuration(strings.TrimSpace(*everyFlag))
		if err != nil || interval < time.Minute {
			fmt.Fprintf(stderr, "error: --every must be a duration >= 1m (e.g. 60m)\n")
			return 2
		}
		*pushFlag = true
		for {
			if code := runOnce(); code != 0 {
				return code
			}
			time.Sleep(interval)
		}

	case "add":
		fs := flag.NewFlagSet("resources add", flag.ContinueOnError)
		fs.SetOutput(stderr)
		categoryFlag := fs.String("category", "cloud", "category (cloud, api, local_model, compute, other)")
		nameFlag := fs.String("name", "", "resource name (e.g. 'Google Colab', 'Kaggle', 'RunPod A100')")
		creditsFlag := fs.String("credits", "", "available credit/balance (e.g. '84 CU', '26/30h GPU', '$18')")
		statusFlag := fs.String("status", "available", "status (available, in_use, exhausted)")
		inUseFlag := fs.Bool("in-use", false, "mark resource as currently in use")
		refreshMinFlag := fs.Int("refresh-min", 60, "expected refresh cadence in minutes (default 60)")
		noteFlag := fs.String("note", "", "optional short note (never secrets)")
		sourceFlag := fs.String("source", "session", "source (session, probe, manual)")
		pushFlag := fs.Bool("push", true, "push to hub")
		workspaceFlag := fs.String("workspace", "", "workspace name")
		harnessFlag := fs.String("harness", "", "harness name")
		profileFlag := fs.String("profile", "", "profile name")
		if done, code := parseFlags(fs, subArgs); done {
			return code
		}
		if strings.TrimSpace(*nameFlag) == "" {
			fmt.Fprintln(stderr, "error: --name is required")
			return 2
		}
		item := coteclient.SessionResourceItem{
			Category:           strings.TrimSpace(*categoryFlag),
			Name:               strings.TrimSpace(*nameFlag),
			Status:             strings.TrimSpace(*statusFlag),
			InUse:              *inUseFlag || strings.TrimSpace(*statusFlag) == "in_use",
			Credits:            strings.TrimSpace(*creditsFlag),
			Note:               strings.TrimSpace(*noteFlag),
			RefreshIntervalMin: *refreshMinFlag,
			Source:             strings.TrimSpace(*sourceFlag),
			UpdatedAt:          time.Now().UTC().Format(time.RFC3339),
		}
		if *pushFlag {
			client, tok, err := resolveNodeClientForResources(*profileFlag, *harnessFlag, *workspaceFlag)
			if err != nil {
				fmt.Fprintf(stderr, "error: %v\n", err)
				return 1
			}
			if err := client.ReportResources(tok, coteclient.ResourceReportPayload{
				SessionItems: []coteclient.SessionResourceItem{item},
			}); err != nil {
				fmt.Fprintf(stderr, "error: %v\n", err)
				return 1
			}
			fmt.Fprintf(stdout, "✓ Reported resource %q (%s, source=%s).\n", item.Name, item.Category, item.Source)
		} else {
			_ = json.NewEncoder(stdout).Encode(item)
		}
		return 0

	case "quota":
		fs := flag.NewFlagSet("resources quota", flag.ContinueOnError)
		fs.SetOutput(stderr)
		harnessTarget := fs.String("harness", "", "harness/provider name (e.g. claude-code, antigravity, codex)")
		planFlag := fs.String("plan", "", "subscription plan tier")
		usedFlag := fs.Int("used", -1, "percent used (0-100)")
		remainingFlag := fs.Int("remaining", -1, "percent remaining (0-100)")
		creditsFlag := fs.String("credits", "", "optional credits/hours string (e.g. '28/30h GPU')")
		resetsFlag := fs.String("resets", "", "next reset time (RFC3339 or duration like 3h30m, 2d, 1d12h)")
		refreshMinFlag := fs.Int("refresh-min", 60, "expected refresh cadence in minutes (default 60)")
		noteFlag := fs.String("note", "", "optional note")
		sourceFlag := fs.String("source", "session", "source (session, probe, manual)")
		pushFlag := fs.Bool("push", true, "push to hub")
		workspaceFlag := fs.String("workspace", "", "workspace name")
		nodeHarnessFlag := fs.String("node-harness", "", "enrolled node harness for auth")
		profileFlag := fs.String("profile", "", "profile name")
		if done, code := parseFlags(fs, subArgs); done {
			return code
		}
		if strings.TrimSpace(*harnessTarget) == "" {
			fmt.Fprintln(stderr, "error: --harness is required (e.g. claude-code, antigravity, codex)")
			return 2
		}
		resetISO, err := parseResetTimestamp(*resetsFlag, time.Now())
		if err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return 2
		}
		entry := coteclient.QuotaEntry{
			Harness:            canonicalHarness(*harnessTarget),
			Plan:               strings.TrimSpace(*planFlag),
			Credits:            strings.TrimSpace(*creditsFlag),
			ResetAt:            resetISO,
			RefreshIntervalMin: *refreshMinFlag,
			Note:               strings.TrimSpace(*noteFlag),
			Source:             strings.TrimSpace(*sourceFlag),
			UpdatedAt:          time.Now().UTC().Format(time.RFC3339),
			AccountFingerprint: accountFingerprint(*harnessTarget),
		}
		if *remainingFlag >= 0 {
			v := *remainingFlag
			entry.RemainingPct = &v
		} else if *usedFlag >= 0 {
			v := *usedFlag
			entry.UsedPct = &v
		}
		if *pushFlag {
			client, tok, err := resolveNodeClientForResources(*profileFlag, *nodeHarnessFlag, *workspaceFlag)
			if err != nil {
				fmt.Fprintf(stderr, "error: %v\n", err)
				return 1
			}
			if err := client.ReportResources(tok, coteclient.ResourceReportPayload{
				Quotas: []coteclient.QuotaEntry{entry},
			}); err != nil {
				fmt.Fprintf(stderr, "error: %v\n", err)
				return 1
			}
			fmt.Fprintf(stdout, "✓ Reported quota for %q (source=%s).\n", entry.Harness, entry.Source)
		} else {
			_ = json.NewEncoder(stdout).Encode(entry)
		}
		return 0

	default:
		fmt.Fprintf(stderr, "error: unknown resources subcommand %q (expected scan, add, or quota)\n", sub)
		return 2
	}
}
