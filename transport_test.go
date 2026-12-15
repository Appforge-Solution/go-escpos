package escpos

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func loopback(t *testing.T) net.Listener {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	return l
}

func TestTCP(t *testing.T) {
	l := loopback(t)
	p, err := ConnectTCP(l.Addr().String(), ProfileEpsonTM80, WithConnectTimeout(time.Second), WithWriteTimeout(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	c, err := l.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := c.SetReadDeadline(time.Now().Add(3 * time.Second)); err != nil {
		t.Fatal(err)
	}
	r := p.NewReceipt().Title("Bistro").KeyValue("Kürtőskalács", "1 850 Ft").QR("https://example.org/42").Feed(3).Cut()
	if err := r.Print(); err != nil {
		t.Fatal(err)
	}
	if err := p.Close(); err != nil {
		t.Fatal(err)
	}
	raw, err := io.ReadAll(c)
	if err != nil || !bytes.Equal(raw, built(t, r)) {
		t.Fatal("wire mismatch", err)
	}
	if err := r.Print(); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatal(err)
	}
}

func TestTimeoutAndCancellation(t *testing.T) {
	l := loopback(t)
	addr := l.Addr().String()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := ConnectTCPContext(ctx, addr, ProfileGeneric58); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := ConnectTCP(addr, ProfileGeneric58, WithConnectTimeout(-1)); err == nil {
		t.Fatal("negative dial timeout")
	}
	p, err := ConnectTCP(addr, ProfileGeneric58, WithWriteTimeout(20*time.Millisecond))
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	c, err := l.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := p.w.(*net.TCPConn).SetWriteBuffer(1024); err != nil {
		t.Fatal(err)
	}
	if err := c.(*net.TCPConn).SetReadBuffer(1024); err != nil {
		t.Fatal(err)
	}
	err = p.NewReceipt().Raw(make([]byte, 4<<20)).Print()
	var timeout net.Error
	if !errors.As(err, &timeout) || !timeout.Timeout() {
		t.Fatalf("expected deadline, got %v", err)
	}
}

func TestDevice(t *testing.T) {
	path := filepath.Join(t.TempDir(), "device")
	if _, err := OpenDevice(path, ProfileGeneric58); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	if _, err := OpenDevice(path, Profile{}); err == nil {
		t.Fatal("bad profile")
	}
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	p, err := OpenDevice(path, ProfileGeneric58)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.NewReceipt().Line("hello").Print(); err != nil {
		t.Fatal(err)
	}
	if err := p.Close(); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil || string(b) != initBytes+"hello\n" {
		t.Fatal("device output", err)
	}
}

type shortWriter struct{ err error }

func (w shortWriter) Write(b []byte) (int, error) { return 1, w.err }

func TestWriter(t *testing.T) {
	if err := New(shortWriter{}, ProfileGeneric80).NewReceipt().Print(); !errors.Is(err, io.ErrShortWrite) {
		t.Fatal(err)
	}
	if err := New(shortWriter{io.ErrClosedPipe}, ProfileGeneric80).NewReceipt().Print(); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatal(err)
	}
	if job().Print() == nil {
		t.Error("nil writer")
	}
	var buf bytes.Buffer
	p := New(&buf, ProfileEpsonTM80)
	var wg sync.WaitGroup
	for range 100 {
		wg.Go(func() {
			if err := p.NewReceipt().Line("x").Print(); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if buf.String() != strings.Repeat(epsonInit+"x\n", 100) {
		t.Fatal("interleaved writes")
	}
	if err := p.Close(); err != nil {
		t.Fatal(err)
	}
}

func waitResult(t *testing.T, ch <-chan error) error {
	t.Helper()
	select {
	case err := <-ch:
		return err
	case <-time.After(3 * time.Second):
		t.Fatal("blocked write or close")
		return nil
	}
}

func TestPrintContextValidation(t *testing.T) {
	var out bytes.Buffer
	p := New(&out, ProfileGeneric58)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r := p.NewReceipt().Line("hello")
	if err := p.PrintContext(ctx, r); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if r.PrintContext(nil) == nil || p.PrintContext(context.Background(), nil) == nil || p.PrintContext(context.Background(), job()) == nil || out.Len() != 0 {
		t.Fatal("invalid job accepted")
	}
	if err := p.PrintContext(context.Background(), p.NewReceipt().Size(0, 0)); err == nil {
		t.Fatal("invalid size")
	}
	ctx, cancel = context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := p.PrintContext(ctx, r); err != nil || out.String() != initBytes+"hello\n" {
		t.Fatal(err)
	}
}

func TestBlockedPrintContext(t *testing.T) {
	for _, abort := range []string{"cancel", "timeout", "close"} {
		t.Run(abort, func(t *testing.T) {
			client, server := net.Pipe()
			defer client.Close()
			defer server.Close()
			p := New(client, ProfileGeneric58, WithWriteTimeout(0))
			p.owned = client
			if err := server.SetReadDeadline(time.Now().Add(3 * time.Second)); err != nil {
				t.Fatal(err)
			}
			var ctx context.Context
			var cancel context.CancelFunc
			if abort == "timeout" {
				ctx, cancel = context.WithTimeout(context.Background(), 200*time.Millisecond)
			} else {
				ctx, cancel = context.WithCancel(context.Background())
			}
			defer cancel()
			result := make(chan error, 1)
			go func() { result <- p.NewReceipt().Line("blocked").PrintContext(ctx) }()
			// Reading only one byte ensures Write has started but cannot finish.
			if _, err := io.ReadFull(server, make([]byte, 1)); err != nil {
				t.Fatal(err)
			}
			queued, stop := context.WithTimeout(context.Background(), 10*time.Millisecond)
			defer stop()
			if err := p.NewReceipt().PrintContext(queued); !errors.Is(err, context.DeadlineExceeded) {
				t.Fatal("queue", err)
			}
			want := context.DeadlineExceeded
			switch abort {
			case "close":
				closing := make(chan error, 1)
				go func() { closing <- p.Close() }()
				if err := waitResult(t, closing); err != nil {
					t.Fatal(err)
				}
				if err := waitResult(t, result); err == nil {
					t.Fatal("write unexpectedly completed")
				}
				if err := p.Close(); err != nil {
					t.Fatal(err)
				}
				if err := p.NewReceipt().Print(); !errors.Is(err, io.ErrClosedPipe) {
					t.Fatal(err)
				}
				return
			case "cancel":
				cancel()
				want = context.Canceled
			}
			if err := waitResult(t, result); !errors.Is(err, want) {
				t.Fatalf("got %v want %v", err, want)
			}
			// A previous callback or expired deadline must not affect a later job.
			go func() { result <- p.NewReceipt().Print() }()
			b := make([]byte, len(initBytes))
			if _, err := io.ReadFull(server, b); err != nil || string(b) != initBytes {
				t.Fatal(err)
			}
			if err := waitResult(t, result); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestFileWriteDeadline(t *testing.T) {
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	defer writer.Close()
	p := New(writer, ProfileGeneric80, WithWriteTimeout(30*time.Millisecond))
	p.owned = writer
	result := make(chan error, 1)
	go func() { result <- p.NewReceipt().Raw(make([]byte, 4<<20)).Print() }()
	if err := waitResult(t, result); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected file timeout, got %v", err)
	}
	if err := p.Close(); err != nil {
		t.Fatal(err)
	}
}

type blockingWriter struct {
	started chan struct{}
	resume  chan struct{}
	out     bytes.Buffer
}

func (w *blockingWriter) Write(b []byte) (int, error) {
	if w.out.Len() == 0 {
		close(w.started)
		<-w.resume
	}
	return w.out.Write(b)
}

func TestPlainWriterCancellation(t *testing.T) {
	w := &blockingWriter{started: make(chan struct{}), resume: make(chan struct{})}
	p := New(w, ProfileGeneric58)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	result := make(chan error, 1)
	r := p.NewReceipt().Text("a")
	go func() { result <- r.PrintContext(ctx) }()
	select {
	case <-w.started:
	case <-time.After(time.Second):
		t.Fatal("write did not start")
	}
	cancel()
	if err := waitResult(t, result); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	r.Text("b")
	queued, stop := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer stop()
	if err := r.PrintContext(queued); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	close(w.resume)
	if err := r.Print(); err != nil || w.out.String() != initBytes+"a"+initBytes+"ab" {
		t.Fatal(err, w.out.String())
	}
}

func TestBorrowedWriteTimeout(t *testing.T) {
	client, server := net.Pipe()
	defer client.Close()
	defer server.Close()
	p := New(client, ProfileGeneric58, WithWriteTimeout(20*time.Millisecond))
	result := make(chan error, 1)
	go func() { result <- p.NewReceipt().Print() }()
	if err := waitResult(t, result); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	if err := p.Close(); err != nil {
		t.Fatal(err)
	}
	// The borrowed connection must remain open and have no stale deadline.
	go func() { _, err := client.Write([]byte("X")); result <- err }()
	if err := server.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	b := make([]byte, 1)
	if _, err := io.ReadFull(server, b); err != nil || b[0] != 'X' {
		t.Fatal(err)
	}
	if err := waitResult(t, result); err != nil {
		t.Fatal(err)
	}
}

func TestWriteTimeoutIncludesQueue(t *testing.T) {
	w := &blockingWriter{started: make(chan struct{}), resume: make(chan struct{})}
	p := New(w, ProfileGeneric58, WithWriteTimeout(100*time.Millisecond))
	defer p.Close()
	defer close(w.resume)
	result := make(chan error, 1)
	go func() { result <- p.NewReceipt().Text("first").Print() }()
	select {
	case <-w.started:
	case <-time.After(time.Second):
		t.Fatal("writer never started")
	}
	// The first caller times out, but the writer still owns the queue slot.
	if err := waitResult(t, result); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	go func() { result <- p.NewReceipt().Text("second").Print() }()
	if err := waitResult(t, result); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
}

type deadlineRecorder struct {
	bytes.Buffer
	deadlines []time.Time
}

func (w *deadlineRecorder) SetWriteDeadline(d time.Time) error {
	w.deadlines = append(w.deadlines, d)
	return nil
}

func TestBorrowedDeadlineReset(t *testing.T) {
	for _, timeout := range []time.Duration{0, time.Minute} {
		w := &deadlineRecorder{}
		p := New(w, ProfileGeneric58, WithWriteTimeout(timeout))
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		deadline, _ := ctx.Deadline()
		err := p.NewReceipt().PrintContext(ctx)
		cancel()
		if err != nil || len(w.deadlines) != 2 || !w.deadlines[0].Equal(deadline) || !w.deadlines[1].IsZero() {
			t.Fatal(err, w.deadlines)
		}
		if err := p.NewReceipt().Print(); err != nil || len(w.deadlines) != 4 || !w.deadlines[3].IsZero() {
			t.Fatal(err, w.deadlines)
		}
	}
}
