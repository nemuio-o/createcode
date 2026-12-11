package sandbox

import (
	"bytes"
	"errors"
	"io"
	"os"
	"sync"
	"time"
)

// maxCaptureBytes bounds the stdout/stderr kept for one run. The rest is
// drained and discarded so a chatty or hostile child cannot exhaust memory.
const maxCaptureBytes = 1 << 20

// captureDrainGrace bounds how long Run waits for a pipe to reach EOF after the
// command exited. A detached grandchild can keep the write end open.
const captureDrainGrace = 2 * time.Second

type captureBuffer struct {
	r  io.ReadCloser
	mu sync.Mutex

	buf       bytes.Buffer
	truncated bool
	readErr   error
	done      chan struct{}
}

func startCapture(r io.ReadCloser) *captureBuffer {
	c := &captureBuffer{r: r, done: make(chan struct{})}
	go c.pump()
	return c
}

func (c *captureBuffer) pump() {
	defer close(c.done)
	defer c.r.Close()

	chunk := make([]byte, 32*1024)
	for {
		n, err := c.r.Read(chunk)
		if n > 0 {
			c.append(chunk[:n])
		}
		if err != nil {
			if !errors.Is(err, io.EOF) && !errors.Is(err, os.ErrClosed) {
				c.fail(err)
			}
			return
		}
	}
}

func (c *captureBuffer) append(p []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	remaining := maxCaptureBytes - c.buf.Len()
	if remaining <= 0 {
		c.truncated = true
		return
	}
	if len(p) > remaining {
		c.truncated = true
		p = p[:remaining]
	}
	_, _ = c.buf.Write(p)
}

func (c *captureBuffer) fail(err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.readErr == nil {
		c.readErr = err
	}
}

// finish waits up to grace for the stream to end. If the write end is still
// held open, it closes the read side, keeps the partial output, and reports
// incomplete. Read errors are returned instead of being reported as empty
// output.
func (c *captureBuffer) finish(grace time.Duration) (string, bool, bool, error) {
	incomplete := false
	if grace > 0 {
		timer := time.NewTimer(grace)
		defer timer.Stop()
		select {
		case <-c.done:
		case <-timer.C:
			incomplete = true
			_ = c.r.Close()
			select {
			case <-c.done:
			case <-time.After(time.Second):
			}
		}
	} else {
		<-c.done
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	if incomplete {
		return c.buf.String(), c.truncated, true, nil
	}
	return c.buf.String(), c.truncated, false, c.readErr
}

func fillCaptures(res *Result, stdout, stderr *captureBuffer) error {
	out, outTruncated, outIncomplete, outErr := stdout.finish(captureDrainGrace)
	errOut, errTruncated, errIncomplete, errErr := stderr.finish(captureDrainGrace)
	res.Stdout = out
	res.Stderr = errOut
	res.StdoutTruncated = outTruncated
	res.StderrTruncated = errTruncated
	res.CaptureIncomplete = outIncomplete || errIncomplete
	return errors.Join(outErr, errErr)
}
