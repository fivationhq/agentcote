package cmd

import (
	"context"
	"crypto/ed25519"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"strings"
	"syscall"
	"time"

	"golang.org/x/term"

	"agentcote/cli/internal/config"
	"agentcote/cli/internal/coteclient"
	"agentcote/cli/internal/signing"
)

const consoleHelp = `ls, or Enter    show the sessions, those that need you first
1               show session 1 with its question and choices
1 2             pick choice 2
1 some text     answer in your own words, or send an instruction if nothing is asked
quit            leave
`

// consoleLookTime is how long something must have been on screen before a line
// can act on it. A line typed ahead was not an answer to what appeared since.
var consoleLookTime = 300 * time.Millisecond

// A person needs longer than this to begin the next line after Enter.
const consolePasteTime = 20 * time.Millisecond

const consoleSignInTime = 15 * time.Minute

// consoleIO is the terminal, so tests can stand in for it.
type consoleIO struct {
	in     io.Reader
	out    io.Writer
	raw    func() (restore func(), err error)
	width  func() int
	browse func(link string) error
}

// RunConsole implements `cote console [--pair] [--profile <name>]`.
func RunConsole(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("console", flag.ContinueOnError)
	fs.SetOutput(stderr)
	pair := fs.Bool("pair", false, "sign in with a pairing code from the dashboard instead of a browser")
	profileFlag := fs.String("profile", "", "profile name")
	setUsage(fs,
		"cote console [--pair] [--profile <name>]",
		"See, answer and steer every session from one terminal. Signs in through the browser each time and saves no login.",
		"  cote console\n  cote console --pair",
	)
	if done, code := parseFlags(fs, args); done {
		return code
	}
	in, inOK := stdin.(*os.File)
	out, outOK := stdout.(*os.File)
	if !inOK || !outOK || !term.IsTerminal(int(in.Fd())) || !term.IsTerminal(int(out.Fd())) {
		fmt.Fprintln(stderr, "error: cote console needs a terminal.")
		return 2
	}
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(stderr, "error: load config: %v\n", err)
		return 1
	}
	profile, err := cfg.Active(*profileFlag)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	// Until the terminal changes mode, Ctrl-C ends the program as usual. After that it is a key.
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGTERM)
	defer cancel()
	return startConsole(ctx, newCoteClient(profile.HubURL, 10*time.Second, profile.ModeCap), *pair, 5*time.Second, consoleIO{
		in:  in,
		out: out,
		raw: func() (func(), error) {
			old, err := term.MakeRaw(int(in.Fd()))
			return func() { _ = term.Restore(int(in.Fd()), old) }, err
		},
		width: func() int {
			w, _, err := term.GetSize(int(out.Fd()))
			if err != nil || w < 40 {
				return 80
			}
			return w
		},
		browse: openBrowser,
	})
}

func openBrowser(link string) error {
	name, args := "xdg-open", []string{link}
	switch runtime.GOOS {
	case "darwin":
		name = "open"
	case "windows":
		name, args = "rundll32", []string{"url.dll,FileProtocolHandler", link}
	}
	c := exec.Command(name, args...)
	if err := c.Start(); err != nil {
		return err
	}
	go func() { _ = c.Wait() }()
	return nil
}

func startConsole(ctx context.Context, client *coteclient.Client, pair bool, poll time.Duration, tio consoleIO) int {
	fail := func(text string) int {
		fmt.Fprintln(tio.out, "error: "+truncateField(text, 400))
		return 1
	}
	if err := client.LoginAllowed(); err != nil {
		return fail(err.Error())
	}
	token, email, err := consoleSignIn(ctx, client, pair || os.Getenv("SSH_CONNECTION") != "", tio)
	if err != nil {
		return fail("sign-in failed: " + err.Error())
	}
	if email = oneLine(email); email != "" {
		email = " as " + email
	}
	fmt.Fprintf(tio.out, "Signed in%s.\n", email)

	restore, err := tio.raw()
	if err != nil {
		return fail(err.Error())
	}
	defer restore()
	keys := &pasteReader{r: tio.in}
	t := term.NewTerminal(struct {
		io.Reader
		io.Writer
	}{keys, tio.out}, "> ")
	t.SetBracketedPasteMode(true)
	defer t.SetBracketedPasteMode(false)

	priv, ok := unlockConsoleKey(client, token, t)
	if !ok {
		return 1
	}
	c := &consoleLoop{client: client, token: token, priv: priv, t: t, keys: keys, width: tio.width, state: newConsoleState()}
	return c.run(ctx, poll)
}

func consoleSignIn(ctx context.Context, client *coteclient.Client, pair bool, tio consoleIO) (token, email string, err error) {
	if pair {
		fmt.Fprint(tio.out, "Pairing code (dashboard: Account > Session & Mobile): ")
		code, err := readPlainLine(tio.in)
		if err != nil {
			return "", "", err
		}
		return client.RedeemQRCode(code)
	}
	ctx, cancel := context.WithTimeout(ctx, consoleSignInTime)
	defer cancel()
	return client.BrowserLogin(ctx, func(link, match string) error {
		fmt.Fprintf(tio.out, "Opening your browser to sign in. If nothing opens, use this link on this computer:\n  %s\n"+
			"Check that the page shows the code %s.\nNo browser here? Press Ctrl-C and run: cote console --pair\n", link, match)
		return tio.browse(link)
	})
}

// readPlainLine reads up to the end of the line and not a byte further: what follows belongs to the terminal.
func readPlainLine(r io.Reader) (string, error) {
	var line []byte
	b := make([]byte, 1)
	for len(line) < 200 {
		n, err := r.Read(b)
		if n == 1 {
			if b[0] == '\n' || b[0] == '\r' {
				return strings.TrimSpace(string(line)), nil
			}
			line = append(line, b[0])
		}
		if err != nil {
			return "", err
		}
	}
	return "", errors.New("that is not a pairing code")
}

// unlockConsoleKey asks for the passphrase if the hub signs messages. A nil key means unsigned.
func unlockConsoleKey(client *coteclient.Client, token string, t *term.Terminal) (priv ed25519.PrivateKey, ok bool) {
	const unsigned = "Messages will not be signed. Machines that require signatures will refuse them."
	info, err := client.GetSigningKey(token)
	if err != nil {
		fmt.Fprintf(t, "error: %s\n", truncateField(err.Error(), 400))
		return nil, false
	}
	if !info.Enabled {
		return nil, true
	}
	if strings.TrimSpace(info.EncryptedBackup) == "" {
		fmt.Fprintln(t, "The hub has no copy of your signing key. "+unsigned)
		return nil, true
	}
	for {
		pass, err := t.ReadPassword("Signing passphrase (Enter to skip): ")
		if err != nil {
			return nil, false
		}
		if pass == "" {
			fmt.Fprintln(t, unsigned)
			return nil, true
		}
		if priv, err := signing.DecryptBackup(info.EncryptedBackup, pass); err == nil {
			return priv, true
		}
		fmt.Fprintln(t, "That passphrase is wrong.")
	}
}

type consoleLoop struct {
	client  *coteclient.Client
	token   string
	priv    ed25519.PrivateKey
	t       *term.Terminal
	keys    *pasteReader
	width   func() int
	state   *consoleState
	lost    bool      // the hub couldn't be reached at the last try
	shownAt time.Time // when something new to act on was last printed
}

type consoleLine struct {
	text   string
	began  time.Time // when its first key was typed
	pasted bool      // came in together with the line before it
}

type consoleList struct {
	sessions []coteclient.SessionSummary
	err      error
	round    int
}

var errOldHub = errors.New("This hub is older than cote console needs. Upgrade the hub first.")

func (c *consoleLoop) fetch() ([]coteclient.SessionSummary, error) {
	list, supported, err := c.client.ConsoleSessions(c.token)
	if err == nil && !supported {
		err = errOldHub
	}
	return list, err
}

func (c *consoleLoop) say(text string) { fmt.Fprintln(c.t, text) }

func (c *consoleLoop) show(text string) {
	fmt.Fprint(c.t, text)
	c.shownAt = time.Now()
}

func (c *consoleLoop) table() {
	c.state.width = c.width()
	c.show(c.state.Table(time.Now()))
}

func (c *consoleLoop) run(ctx context.Context, poll time.Duration) int {
	_ = c.t.SetSize(c.width(), 24)
	list, err := c.fetch()
	if err != nil {
		fmt.Fprintf(c.t, "error: %s\n", truncateField(err.Error(), 400))
		return 1
	}
	needs := len(c.state.Update(list))
	many := func(n int, one, more string) string {
		if n == 1 {
			return one
		}
		return more
	}
	count := "none needs"
	if needs > 0 {
		count = fmt.Sprintf("%d %s", needs, many(needs, "needs", "need"))
	}
	fmt.Fprintf(c.t, "%d %s, %s you. Type ? for help.\n\n", len(list), many(len(list), "session", "sessions"), count)
	c.table()

	// Room for many lines: reading must go on while a message is being sent, or
	// the rest of a paste looks as if it was typed after it.
	// ponytail: a longer paste could block again; a queue without a limit would fix that.
	lines := make(chan consoleLine, 1000)
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		defer close(lines)
		var before time.Time // when the previous line ended
		for {
			c.keys.first = time.Time{}
			text, err := c.t.ReadLine()
			if err != nil {
				return
			}
			line := consoleLine{text: text, began: c.keys.first}
			if line.began.IsZero() { // it was read in one go with the previous line
				line.began = before
			}
			line.pasted = line.began.Sub(before) < consolePasteTime
			before = time.Now()
			select {
			case lines <- line:
			case <-stop:
				return
			}
		}
	}()

	// One request at a time, so typing is never held up. A list asked for
	// before a message was sent is old news and is dropped.
	lists := make(chan consoleList, 1)
	round, asking := 0, false
	ask := func() {
		if asking {
			return
		}
		asking = true
		go func(round int) {
			l, err := c.fetch()
			lists <- consoleList{l, err, round}
		}(round)
	}
	ticker := time.NewTicker(poll)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return 0
		case <-ticker.C:
			_ = c.t.SetSize(c.width(), 24)
			ask()
		case l := <-lists:
			asking = false
			if l.round != round {
				ask()
				continue
			}
			if code, done := c.update(l.sessions, l.err); done {
				return code
			}
		case line, ok := <-lines:
			if !ok {
				return 0
			}
			code, done, sent := c.handle(line)
			if done {
				return code
			}
			if sent {
				round++
				ask()
			}
		}
	}
}

// update takes a new list, or says once that there is none.
func (c *consoleLoop) update(list []coteclient.SessionSummary, err error) (code int, done bool) {
	switch {
	case errors.Is(err, coteclient.ErrUnauthorized):
		c.say("Your login has expired. Start cote console again.")
		return 1, true
	case errors.Is(err, errOldHub):
		c.say(err.Error())
		return 1, true
	case err != nil:
		if !c.lost {
			c.say("The hub can't be reached. The list may be out of date; trying again.")
		}
		c.lost = true
		return 0, false
	}
	if c.lost {
		c.say("Connected again.")
		c.lost = false
	}
	for _, n := range c.state.Update(list) {
		s, _ := c.state.session(n)
		c.say(truncateField(fmt.Sprintf("%s  %d %s needs you: %s", time.Now().Format("15:04"), n, projectLabel(s), oneLine(openRequestOf(s).text)), c.width()))
	}
	return 0, false
}

func (c *consoleLoop) handle(line consoleLine) (code int, done, sent bool) {
	act := c.state.Parse(SanitizePeerText(line.text))
	if act.Send != nil && line.began.Before(c.shownAt.Add(consoleLookTime)) {
		c.say("Nothing was sent. Something new appeared while you were typing; check it and try again.")
		return 0, false, false
	}
	if act.Send != nil && line.pasted {
		c.say("Nothing was sent. This line came in together with the one before it; send pasted lines one at a time.")
		return 0, false, false
	}
	if act.Say != "" {
		c.say(act.Say)
	}
	switch {
	case act.Quit:
		return 0, true, false
	case act.Help:
		c.say(strings.TrimRight(consoleHelp, "\n"))
	case act.List:
		c.table()
	case act.Show > 0:
		c.show(c.state.Detail(act.Show, time.Now()))
	case act.Send != nil:
		code, done = c.send(*act.Send)
		return code, done, true
	}
	return 0, false, false
}

func (c *consoleLoop) send(m consoleSend) (code int, done bool) {
	env := signing.Envelope{SessionID: m.SessionID, Kind: m.Kind, Body: m.Body, Choice: m.Choice}
	if c.priv != nil {
		signed, err := signing.SignControl(c.priv, m.SessionID, m.Kind, m.Body, m.Choice, time.Now(), signing.DefaultTTL)
		if err != nil {
			c.say("Nothing was sent: " + truncateField(err.Error(), 300))
			return 0, false
		}
		env = signed
	}
	waiting, err := c.client.SendExpected(c.token, env, m.ProjectID, m.RequestID)
	switch {
	case err == nil:
		note := ""
		switch c.state.sessions[m.SessionID].Harness {
		case "codex":
			note = "\n" + `Codex reads it when its agent runs "cote inbox".`
		case "antigravity":
			note = "\nIt is read when the turn ends."
		default:
			if m.Kind == "answer" && !waiting {
				note = "\nThe question may already be open in its own terminal. If so, answer it there too, or it stays there; yours then arrives when the turn ends."
			}
		}
		c.say(fmt.Sprintf("Queued for %s: %s%s", m.Label, oneLine(m.Body), note))
	case errors.Is(err, coteclient.ErrSessionChanged):
		list, ferr := c.fetch()
		if code, done := c.update(list, ferr); done {
			return code, done
		}
		c.say("Nothing was sent. This session has changed:")
		c.show(c.state.Detail(c.state.number(m.SessionID), time.Now()))
	case errors.Is(err, coteclient.ErrUnauthorized):
		return c.update(nil, err)
	case errors.Is(err, coteclient.ErrNoReply):
		c.say("No reply from the hub. The message may have been queued; check before sending it again.")
	default:
		c.say("Nothing was sent: " + truncateField(err.Error(), 300))
	}
	return 0, false
}

// pasteReader turns line breaks inside pasted text into spaces, so a pasted
// block stays one message and its lines are never taken as commands.
type pasteReader struct {
	r       io.Reader
	last    string
	pasting bool
	first   time.Time // of the first key since this was last cleared
}

func (p *pasteReader) Read(buf []byte) (int, error) {
	n, err := p.r.Read(buf)
	if p.first.IsZero() {
		p.first = time.Now()
	}
	for i, b := range buf[:n] {
		p.last += string(rune(b))
		if len(p.last) > 12 {
			p.last = p.last[len(p.last)-12:]
		}
		if strings.HasSuffix(p.last, "\x1b[200~") {
			p.pasting = true
		} else if strings.HasSuffix(p.last, "\x1b[201~") {
			p.pasting = false
		}
		if p.pasting && (b == '\r' || b == '\n') {
			buf[i] = ' '
		}
	}
	return n, err
}
