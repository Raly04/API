// glx manages AppImages from the command line.
package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"

	"glx/internal/selfupdate"
	"glx/internal/source"
	"glx/internal/update"
)

var (
	version = "0.2.0"
	commit  = "unknown" // set at build time: -X main.commit=<git short hash>
)

// Replaceable in tests.
var (
	newLatester   = func() update.Latester { return source.NewGitHub() }
	httpClient    *http.Client // nil → update.Apply default
	runSelfUpdate = selfupdate.Run
)

const usage = `glx — gestionnaire d'AppImage

Usage :
  glx add <fichier> [--id ID] [--source github:owner/repo[#motif]] [--keep] [--yes]
  glx list [--json]
  glx info <id> [--json]
  glx remove <id> [--keep-file] [--yes]
  glx source <id> github:owner/repo[#motif] | --clear
  glx check [id…] [--json]
  glx update <id…> | --all [--yes]
  glx doctor [--fix] [--yes]
  glx self-update [--repo URL]   met glx lui-même à jour depuis son dépôt git
  glx version

Variables : GLX_APPS_DIR (défaut ~/AppImages), GITHUB_TOKEN (limite de l'API GitHub),
            GLX_REPO (dépôt de glx pour self-update).
`

// errUsage marks command-line mistakes (exit code 2).
type errUsage struct{ msg string }

func (e errUsage) Error() string { return e.msg }

// errDeclined marks an operation the user refused at a prompt (exit code 1).
var errDeclined = errors.New("annulé")

type cli struct {
	in       *bufio.Reader
	out, err io.Writer
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	c := &cli{in: bufio.NewReader(stdin), out: stdout, err: stderr}
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return 2
	}
	cmds := map[string]func([]string) error{
		"add": c.add, "list": c.list, "info": c.info, "remove": c.remove, "source": c.source,
		"check": c.check, "update": c.update, "doctor": c.doctor, "self-update": c.selfUpdate,
	}
	var err error
	switch name := args[0]; name {
	case "version", "--version":
		fmt.Fprintf(stdout, "glx %s (%s)\n", version, commit)
		return 0
	case "help", "-h", "--help":
		fmt.Fprint(stdout, usage)
		return 0
	default:
		fn, ok := cmds[name]
		if !ok {
			fmt.Fprintf(stderr, "glx: commande inconnue %q\n\n%s", name, usage)
			return 2
		}
		err = fn(args[1:])
	}
	var ue errUsage
	switch {
	case err == nil:
		return 0
	case errors.As(err, &ue):
		fmt.Fprintf(stderr, "glx: %s\n", ue.msg)
		return 2
	case errors.Is(err, errDeclined):
		fmt.Fprintln(stderr, "glx: annulé")
		return 1
	default:
		fmt.Fprintf(stderr, "glx: %v\n", err)
		return 1
	}
}

// parse parses flags that may appear before or after positional arguments.
func parse(fs *flag.FlagSet, args []string) ([]string, error) {
	fs.SetOutput(io.Discard)
	var pos []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, errUsage{err.Error()}
		}
		args = fs.Args()
		if len(args) == 0 {
			return pos, nil
		}
		pos = append(pos, args[0])
		args = args[1:]
	}
}

// confirm asks a yes/no question; default is no.
func (c *cli) confirm(question string) bool {
	fmt.Fprintf(c.out, "%s [o/N] ", question)
	line, _ := c.in.ReadString('\n')
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "o", "oui", "y", "yes":
		return true
	}
	return false
}
