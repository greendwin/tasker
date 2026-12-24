// This file is sync's no-prompt mode: git, its helpers and ssh fail where
// they would otherwise ask, so that a sync can run under the TUI.
package gitbug

import (
	"strings"
	"time"

	"github.com/git-bug/gitconfig"
)

// quietNetTimeout is netTimeout in no-prompt mode.
var quietNetTimeout = 60 * time.Second

// noPromptEnv is what no-prompt mode adds to git's environment. An empty
// GIT_ASKPASS also switches off core.askPass and SSH_ASKPASS for git.
func noPromptEnv(sshCommand string) []string {
	env := []string{
		"GIT_TERMINAL_PROMPT=0",
		"GIT_ASKPASS=",
		"SSH_ASKPASS_REQUIRE=never",
		"GCM_INTERACTIVE=never",
	}
	if sshCommand != "" {
		env = append(env, "GIT_SSH_COMMAND="+sshCommand)
	}
	return env
}

// noPromptSSH is the GIT_SSH_COMMAND that runs the ssh git would run, told not
// to ask; "" leaves git's choice alone, because the command may take no
// options.
func noPromptSSH(getenv func(string) string, cfg *gitconfig.Config) string {
	config := func(key string) string {
		e, _ := cfg.Get(key)
		return e.Value
	}
	var name string // the program command runs
	command := getenv("GIT_SSH_COMMAND")
	if command == "" {
		command = config("core.sshCommand")
	}
	if command == "" {
		command = "ssh"
		if program := getenv("GIT_SSH"); program != "" {
			// A program's path, where the others are shell command lines.
			command = "'" + strings.ReplaceAll(program, "'", `'\''`) + "'"
			name = program
		}
	}
	if name == "" {
		name = firstWord(command)
	}
	variant := getenv("GIT_SSH_VARIANT")
	if variant == "" {
		variant = config("ssh.variant")
	}
	if variant == "" || variant == "auto" {
		name = strings.ToLower(name[strings.LastIndexAny(name, `/\`)+1:])
		variant = strings.TrimSuffix(name, ".exe")
	}
	switch variant {
	case "ssh":
		return command + " -o BatchMode=yes"
	case "plink", "putty", "tortoiseplink":
		return command + " -batch"
	}
	return ""
}

// firstWord is the program a shell command line starts with, without quotes
// around it.
func firstWord(command string) string {
	word := strings.TrimSpace(command)
	if word != "" && (word[0] == '"' || word[0] == '\'') {
		word, _, _ = strings.Cut(word[1:], word[:1])
	} else if i := strings.IndexAny(word, " \t"); i >= 0 {
		word = word[:i]
	}
	return word
}
