package blueprint

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"
)

// runLogged runs exe with args in dir, streaming combined stdout/stderr line by line
// (splitting on \r too, for progress output) to logf and onLine. It returns the exit code;
// err is only set when the process could not run or the context was cancelled.
// Cancellation kills the whole process tree.
func runLogged(ctx context.Context, dir string, env []string, logf func(string), onLine func(string), exe string, args ...string) (int, error) {
	return runCmd(ctx, exec.CommandContext(ctx, exe, args...), dir, env, logf, onLine)
}

// runShell runs a script line with the OS shell (sh -c / cmd /S /C).
func runShell(ctx context.Context, dir string, env []string, logf func(string), script string) (int, error) {
	return runCmd(ctx, shellCommand(ctx, script), dir, env, logf, nil)
}

func runCmd(ctx context.Context, cmd *exec.Cmd, dir string, env []string, logf func(string), onLine func(string)) (int, error) {
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	cmd.Stdin = nil
	setProcessGroup(cmd)
	cmd.Cancel = func() error { return killTree(cmd) }
	cmd.WaitDelay = 5 * time.Second
	pr, pw := io.Pipe()
	cmd.Stdout = pw
	cmd.Stderr = pw
	if err := cmd.Start(); err != nil {
		pw.Close()
		return -1, err
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		sc := bufio.NewScanner(pr)
		sc.Buffer(make([]byte, 64<<10), 1<<20)
		sc.Split(scanLinesCR)
		for sc.Scan() {
			line := strings.TrimRight(sc.Text(), " \t")
			if line == "" {
				continue
			}
			if logf != nil {
				logf(line)
			}
			if onLine != nil {
				onLine(line)
			}
		}
		io.Copy(io.Discard, pr)
	}()
	err := cmd.Wait()
	pw.Close()
	<-done
	if ctx.Err() != nil {
		return -1, ctx.Err()
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return ee.ExitCode(), nil
	}
	if err != nil {
		return -1, err
	}
	return 0, nil
}

// scanLinesCR is bufio.ScanLines that also treats a lone \r as a line end.
func scanLinesCR(data []byte, atEOF bool) (int, []byte, error) {
	if atEOF && len(data) == 0 {
		return 0, nil, nil
	}
	if i := bytes.IndexAny(data, "\r\n"); i >= 0 {
		j := i + 1
		if data[i] == '\r' && j < len(data) && data[j] == '\n' {
			j++
		}
		return j, data[:i], nil
	}
	if atEOF {
		return len(data), data, nil
	}
	return 0, nil, nil
}
