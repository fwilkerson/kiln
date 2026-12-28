// Package coprocess keeps a program running, and puts one request after the other to it. The board asks the same things
// each second, and a new process for each would cost far more than its answer.
//
//	objects := coprocess.New(func() *exec.Cmd { return exec.Command("git", "cat-file", "--batch") })
//	head, body, err := objects.Ask(ctx, "main:README.md")
//
// A request is a line on the program's standard input. The program answers as git cat-file --batch does. A first line
// ends in the size of what follows it: that many bytes, and a line break. Where the program has nothing by that name,
// the first line ends in "missing" instead, and nothing follows. The program has to end once its input does, so it
// never outlives the one who asks.
package coprocess

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// ErrMissing is the error for a request that names nothing.
var ErrMissing = errors.New("missing")

// Program answers one request at a time, whoever asks. It starts with the first one, and again after it ended.
type Program struct {
	command func() *exec.Cmd
	// free holds the running program, or nil for none, while nobody asks it.
	free chan *process
}

// New returns a program that command makes each time it has to start.
func New(command func() *exec.Cmd) *Program {
	p := &Program{command: command, free: make(chan *process, 1)}
	p.free <- nil

	return p
}

// Ask returns the answer to a request: its first line without the size, and what follows. Where a program that ran
// already fails to answer, Ask starts a new one and sends the request again. So the program may get a request twice.
func (p *Program) Ask(ctx context.Context, request string) (head string, body []byte, err error) {
	if strings.Contains(request, "\n") {
		return "", nil, fmt.Errorf("%q holds a line break", request)
	}

	var running *process
	select {
	case <-ctx.Done():
		return "", nil, ctx.Err()
	case running = <-p.free:
	}

	defer func() { p.free <- running }()

	for {
		old := running != nil
		if !old {
			if running, err = start(p.command()); err != nil {
				return "", nil, err
			}
		}

		head, body, err = running.ask(ctx, request)
		if err == nil || errors.Is(err, ErrMissing) {
			return head, body, err
		}

		// What is left of the answer would pass for the next one.
		err = running.end(err)
		running = nil

		if ctx.Err() != nil {
			return "", nil, ctx.Err()
		}

		if !old {
			return "", nil, err
		}
	}
}

type process struct {
	cmd    *exec.Cmd
	in     io.WriteCloser
	out    io.ReadCloser
	lines  *bufio.Reader
	failed bytes.Buffer
}

func (p *process) ask(ctx context.Context, request string) (head string, body []byte, err error) {
	stop := context.AfterFunc(ctx, func() { p.out.Close() })
	defer stop()

	// Where this fails, the program has ended, and why shows below.
	_, _ = io.WriteString(p.in, request+"\n")

	line, err := p.lines.ReadString('\n')
	if err != nil {
		return "", nil, err
	}

	line = strings.TrimSuffix(line, "\n")
	if strings.HasSuffix(line, " missing") {
		return "", nil, fmt.Errorf("%s: %w", request, ErrMissing)
	}

	at := strings.LastIndex(line, " ")
	size, err := strconv.Atoi(line[at+1:])
	if err != nil || at < 0 || size < 0 {
		return "", nil, fmt.Errorf("it answers %q", line)
	}

	body = make([]byte, size+1)
	if _, err := io.ReadFull(p.lines, body); err != nil {
		return "", nil, err
	}

	return line[:at], body[:size], nil
}

// end ends the program, and returns why it gave no answer.
func (p *process) end(why error) error {
	p.in.Close()

	if !errors.Is(why, io.EOF) {
		_ = p.cmd.Process.Kill()
	}

	err := p.cmd.Wait()
	if errors.Is(why, io.EOF) {
		why = cmp.Or(err, errors.New("it ended without an answer"))
	}

	return fmt.Errorf("%s: %w: %s", p.cmd.Args[0], why, strings.TrimSpace(p.failed.String()))
}

func start(cmd *exec.Cmd) (*process, error) {
	p := &process{cmd: cmd}
	cmd.Stderr = &p.failed

	cmd.WaitDelay = time.Second // for a program of its own that it leaves running

	var err error
	if p.in, err = cmd.StdinPipe(); err != nil {
		return nil, err
	}

	if p.out, err = cmd.StdoutPipe(); err != nil {
		return nil, err
	}

	if err := cmd.Start(); err != nil {
		return nil, err
	}

	p.lines = bufio.NewReader(p.out)

	return p, nil
}
