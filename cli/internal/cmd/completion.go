package cmd

import (
	"flag"
	"fmt"
	"io"
	"strings"
)

// RunCompletion implements `cote completion <zsh|bash|fish>`.
func RunCompletion(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("completion", flag.ContinueOnError)
	fs.SetOutput(stderr)
	setUsage(fs,
		"cote completion <zsh|bash|fish>",
		"Generate shell completion script for zsh, bash, or fish.",
		"  cote completion zsh > \"${fpath[1]}/_cote\"\n  cote completion bash > /etc/bash_completion.d/cote\n  cote completion fish > ~/.config/fish/completions/cote.fish",
	)

	if done, code := parseFlags(fs, args); done {
		return code
	}

	rest := fs.Args()
	if len(rest) == 0 {
		fmt.Fprintln(stderr, "error: shell name is required (zsh, bash, or fish)")
		return 2
	}

	shell := strings.ToLower(strings.TrimSpace(rest[0]))
	switch shell {
	case "zsh":
		_, _ = io.WriteString(stdout, zshCompletionScript)
		return 0
	case "bash":
		_, _ = io.WriteString(stdout, bashCompletionScript)
		return 0
	case "fish":
		_, _ = io.WriteString(stdout, fishCompletionScript)
		return 0
	default:
		fmt.Fprintf(stderr, "error: unsupported shell %q (expected zsh, bash, or fish)\n", rest[0])
		return 2
	}
}

const zshCompletionScript = `#compdef cote

_cote() {
  local -a commands
  commands=(
    'init:One-command setup: login, rules, harness skill, and enroll'
    'login:Save AgentCote server URL for a profile'
    'enroll:Enroll this machine and harness with AgentCote'
    'rules:Initialize, add, or list workspace rules'
    'setup-harness:Install monitor-only skill/plugin for a harness'
    'doctor:Check local AgentCote readiness and node auth'
    'add:Register the current project with AgentCote'
    'remove:Unregister/archive the current project and silence local hooks'
    'unregister:Alias for remove'
    'projects:List active projects across enrolled workspaces'
    'context:Show current project summary and recent updates'
    'scan:Discover local git repos and optionally register them'
    'status:Emit a short status update for the current session'
    'outcome:Suggest that this project is paused, dropped or done'
    'mode:Inspect or set local mode (monitor or control)'
    'collab:Inspect or set local collaboration level and hub work delegation (Beta)'
    'chat:Read or post in workspace collaboration chatrooms (Beta)'
    'peers:List non-isolated peer sessions in the current workspace (Beta)'
    'memory:List or propose curated shared workspace memory entries (Beta)'
    'claim:Acquire, list, or release advisory TTL branch/file claims (Beta)'
    'resources:Probe/report non-secret compute, credits, and subscription quotas (Beta)'
    'trust:Pin owner Ed25519 control signing key and enforcement'
    'inbox:Lease and acknowledge queued owner messages (control mode)'
    'listen:Subscribe to SSE wake-up events for queued messages (control mode)'
    'emit:Emit a session event (monitor-only, always exits 0)'
    'update:Check for or install checksum-verified CLI updates'
    'debug:Inspect or toggle redacted local CLI debug logging'
    'ls:List active sessions across enrolled workspaces'
    'watch:Continuously refresh active sessions table'
    'owner-login:Redeem a single-use pairing code for owner CLI access'
    'console:See, answer and steer every session from one terminal'
    'steer:Send an owner instruction or answer to an active session'
    'hook-test:Validate installed hooks, effective mode, and hub reachability'
    'completion:Generate shell completion script (zsh, bash, fish)'
    'reset:Remove local CLI config, credentials, state, and optional skills'
    'help:Show help for cote or a specific subcommand'
    'version:Print version'
  )

  if (( CURRENT == 2 )); then
    _describe -t commands 'cote commands' commands
    return
  fi

  case "${words[2]}" in
    debug)
      _values 'debug subcommand' status on off tail clear
      ;;
    rules)
      _values 'rules subcommand' init add list
      ;;
    mode)
      _values 'mode subcommand' set
      ;;
    completion)
      _values 'shell' zsh bash fish
      ;;
    update)
      _arguments \
        '--check[check for newer version without installing]' \
        '--version[install specific release tag]:version:' \
        '--force[reinstall even if already on target version]' \
        '--refresh-hooks[refresh installed harness integrations without downloading binary]' \
        '--auto[configure auto-update notices]:mode:(on off status)' \
        '--release-base[override release base URL]:url:' \
        '--target[override binary destination path]:path:_files' \
        '--yes[non-interactive confirmation]' \
        '--json[output machine-readable JSON]'
      ;;
    hook-test)
      _arguments \
        '--harness[harness name]:harness:(claude-code antigravity codex)' \
        '--two-way[verify two-way control/inbox delivery readiness]' \
        '--profile[profile name]:profile:' \
        '--json[output machine-readable JSON]'
      ;;
    ls)
      _arguments \
        '--workspace[filter by workspace]:workspace:' \
        '--profile[profile name]:profile:' \
        '--harness[harness name]:harness:(claude-code antigravity codex)' \
        '--json[output machine-readable JSON]'
      ;;
    watch)
      _arguments \
        '--interval[refresh interval]:duration:' \
        '--workspace[filter by workspace]:workspace:' \
        '--profile[profile name]:profile:'
      ;;
    console)
      _arguments \
        '--pair[Sign in with a pairing code instead of a browser]' \
        '--profile[profile name]:profile:'
      ;;
    owner-login)
      _arguments \
        '--code[8-char pairing code]:code:' \
        '--clear[Remove the saved owner login and signing key]' \
        '--url[hub URL]:url:' \
        '--profile[profile name]:profile:'
      ;;
    steer)
      _arguments \
        '--session[target session ID]:session:' \
        '--text[message text]:text:' \
        '--kind[message kind]:kind:(instruction answer stop)' \
        '--profile[profile name]:profile:' \
        '--json[output machine-readable JSON]'
      ;;
  esac
}

compdef _cote cote
`

const bashCompletionScript = `# bash completion for cote

_cote_completions() {
  local cur prev cmd
  COMPREPLY=()
  cur="${COMP_WORDS[COMP_CWORD]}"
  prev="${COMP_WORDS[COMP_CWORD-1]}"
  cmd="${COMP_WORDS[1]}"

  local commands="init login enroll rules setup-harness doctor add link remove unregister projects context scan status outcome mode collab chat peers memory claim resources trust inbox listen emit update debug ls watch console owner-login steer hook-test completion reset help version"

  if [[ ${COMP_CWORD} -eq 1 ]]; then
    COMPREPLY=( $(compgen -W "${commands}" -- "${cur}") )
    return 0
  fi

  case "${cmd}" in
    debug)
      COMPREPLY=( $(compgen -W "status on off tail clear --lines --json" -- "${cur}") )
      ;;
    rules)
      COMPREPLY=( $(compgen -W "init add list --match --workspace --mode" -- "${cur}") )
      ;;
    mode)
      COMPREPLY=( $(compgen -W "set monitor control --profile" -- "${cur}") )
      ;;
    completion)
      COMPREPLY=( $(compgen -W "zsh bash fish" -- "${cur}") )
      ;;
    update)
      COMPREPLY=( $(compgen -W "--check --version --force --refresh-hooks --auto --release-base --target --yes --json" -- "${cur}") )
      ;;
    hook-test)
      COMPREPLY=( $(compgen -W "--harness --two-way --profile --json" -- "${cur}") )
      ;;
    ls)
      COMPREPLY=( $(compgen -W "--workspace --profile --harness --json" -- "${cur}") )
      ;;
    watch)
      COMPREPLY=( $(compgen -W "--interval --workspace --profile --harness" -- "${cur}") )
      ;;
    console)
      COMPREPLY=( $(compgen -W "--pair --profile" -- "${cur}") )
      ;;
    owner-login)
      COMPREPLY=( $(compgen -W "--code --clear --url --profile" -- "${cur}") )
      ;;
    steer)
      COMPREPLY=( $(compgen -W "--session --text --kind --profile --json" -- "${cur}") )
      ;;
    doctor)
      COMPREPLY=( $(compgen -W "--harness --profile --smoke --apply-update --json" -- "${cur}") )
      ;;
  esac
}

complete -F _cote_completions cote
`

const fishCompletionScript = `# fish completion for cote

complete -c cote -f
complete -c cote -n "__fish_use_subcommand" -a "init" -d "One-command setup: login, rules, harness skill, and enroll"
complete -c cote -n "__fish_use_subcommand" -a "login" -d "Save AgentCote server URL for a profile"
complete -c cote -n "__fish_use_subcommand" -a "enroll" -d "Enroll this machine and harness with AgentCote"
complete -c cote -n "__fish_use_subcommand" -a "rules" -d "Initialize, add, or list workspace rules"
complete -c cote -n "__fish_use_subcommand" -a "setup-harness" -d "Install monitor-only skill/plugin for a harness"
complete -c cote -n "__fish_use_subcommand" -a "doctor" -d "Check local AgentCote readiness and node auth"
complete -c cote -n "__fish_use_subcommand" -a "add" -d "Register the current project with AgentCote"
complete -c cote -n "__fish_use_subcommand" -a "remove" -d "Unregister/archive the current project and silence local hooks"
complete -c cote -n "__fish_use_subcommand" -a "unregister" -d "Alias for remove"
complete -c cote -n "__fish_use_subcommand" -a "projects" -d "List active projects across enrolled workspaces"
complete -c cote -n "__fish_use_subcommand" -a "context" -d "Show current project summary and recent updates"
complete -c cote -n "__fish_use_subcommand" -a "scan" -d "Discover local git repos and optionally register them"
complete -c cote -n "__fish_use_subcommand" -a "status" -d "Emit a short status update for the current session"
complete -c cote -n "__fish_use_subcommand" -a "outcome" -d "Suggest that this project is paused, dropped or done"
complete -c cote -n "__fish_use_subcommand" -a "mode" -d "Inspect or set local mode (monitor or control)"
complete -c cote -n "__fish_use_subcommand" -a "collab" -d "Inspect or set local collaboration level and hub work delegation (Beta)"
complete -c cote -n "__fish_use_subcommand" -a "chat" -d "Read or post in workspace collaboration chatrooms (Beta)"
complete -c cote -n "__fish_use_subcommand" -a "peers" -d "List non-isolated peer sessions in the current workspace (Beta)"
complete -c cote -n "__fish_use_subcommand" -a "memory" -d "List or propose curated shared workspace memory entries (Beta)"
complete -c cote -n "__fish_use_subcommand" -a "claim" -d "Acquire, list, or release advisory TTL branch/file claims (Beta)"
complete -c cote -n "__fish_use_subcommand" -a "resources" -d "Probe/report non-secret compute, credits, and subscription quotas (Beta)"
complete -c cote -n "__fish_use_subcommand" -a "inbox" -d "Lease and acknowledge queued owner messages (control mode)"
complete -c cote -n "__fish_use_subcommand" -a "listen" -d "Subscribe to SSE wake-up events for queued messages"
complete -c cote -n "__fish_use_subcommand" -a "emit" -d "Emit a session event (monitor-only, always exits 0)"
complete -c cote -n "__fish_use_subcommand" -a "update" -d "Check for or install checksum-verified CLI updates"
complete -c cote -n "__fish_use_subcommand" -a "debug" -d "Inspect or toggle redacted local CLI debug logging"
complete -c cote -n "__fish_use_subcommand" -a "ls" -d "List active sessions across enrolled workspaces"
complete -c cote -n "__fish_use_subcommand" -a "watch" -d "Continuously refresh active sessions table"
complete -c cote -n "__fish_use_subcommand" -a "owner-login" -d "Redeem a single-use pairing code for owner CLI access"
complete -c cote -n "__fish_use_subcommand" -a "console" -d "See, answer and steer every session from one terminal"
complete -c cote -n "__fish_use_subcommand" -a "steer" -d "Send an owner instruction or answer to an active session"
complete -c cote -n "__fish_use_subcommand" -a "hook-test" -d "Validate installed hooks, effective mode, and hub reachability"
complete -c cote -n "__fish_use_subcommand" -a "completion" -d "Generate shell completion script (zsh, bash, fish)"
complete -c cote -n "__fish_use_subcommand" -a "reset" -d "Remove local CLI config, credentials, state, and optional skills"
complete -c cote -n "__fish_use_subcommand" -a "help" -d "Show help for cote or a specific subcommand"
complete -c cote -n "__fish_use_subcommand" -a "version" -d "Print version"

complete -c cote -n "__fish_seen_subcommand_from debug" -a "status on off tail clear"
complete -c cote -n "__fish_seen_subcommand_from rules" -a "init add list"
complete -c cote -n "__fish_seen_subcommand_from mode" -a "set"
complete -c cote -n "__fish_seen_subcommand_from completion" -a "zsh bash fish"
complete -c cote -n "__fish_seen_subcommand_from update" -l check -d "Check for newer version"
complete -c cote -n "__fish_seen_subcommand_from update" -l force -d "Reinstall even if same version"
complete -c cote -n "__fish_seen_subcommand_from update" -l refresh-hooks -d "Refresh installed hooks without downloading"
complete -c cote -n "__fish_seen_subcommand_from update" -l json -d "Output JSON"
complete -c cote -n "__fish_seen_subcommand_from hook-test" -l two-way -d "Verify two-way control/inbox readiness"
complete -c cote -n "__fish_seen_subcommand_from hook-test" -l json -d "Output JSON"
`
